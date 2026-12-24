#include <algorithm>
#include <array>
#include <atomic>
#include <charconv>
#include <cctype>
#include <chrono>
#include <condition_variable>
#include <cstdint>
#include <cstdio>
#include <cstdlib>
#include <ctime>
#include <filesystem>
#include <fstream>
#include <functional>
#include <iostream>
#include <iomanip>
#include <limits>
#include <memory>
#include <mutex>
#include <optional>
#include <queue>
#include <sstream>
#include <stdexcept>
#include <string>
#include <string_view>
#include <thread>
#include <utility>
#include <unordered_map>
#include <vector>

#include <sqlite3.h>
#include <nlohmann/json.hpp>

namespace fs = std::filesystem;
using Json = nlohmann::json;
using Clock = std::chrono::steady_clock;

constexpr const char* VERSION = "3.1";
constexpr std::size_t DEFAULT_BATCH_SIZE = 5000;
constexpr std::size_t DEFAULT_CHUNK_LINES = 1000;
constexpr std::size_t DEFAULT_QUEUE_CAPACITY = 16;
constexpr int DEFAULT_CACHE_SIZE_MB = 32;

struct Config {
    fs::path input{"."};
    fs::path output{"./output"};
    std::size_t workers{4};
    std::size_t batch_size{DEFAULT_BATCH_SIZE};
    std::size_t chunk_lines{DEFAULT_CHUNK_LINES};
    std::size_t queue_capacity{DEFAULT_QUEUE_CAPACITY};
    int cache_size_mb{DEFAULT_CACHE_SIZE_MB};
};

struct Stats {
    std::uint64_t candidates{};
    std::uint64_t ipv4_found{};
    std::uint64_t cidr_found{};
    std::uint64_t invalid{};
    std::uint64_t ipv4_unique{};
    std::uint64_t ipv4_duplicates{};
    std::uint64_t cidr_unique{};
    std::uint64_t cidr_duplicates{};
    std::uint64_t public_ipv4{};
    std::uint64_t public_cidr{};
    std::uint64_t files_processed{};
    std::uint64_t chunks_processed{};
    std::uint64_t file_errors{};

    Stats& operator+=(const Stats& other) {
        candidates += other.candidates;
        ipv4_found += other.ipv4_found;
        cidr_found += other.cidr_found;
        invalid += other.invalid;
        ipv4_unique += other.ipv4_unique;
        ipv4_duplicates += other.ipv4_duplicates;
        cidr_unique += other.cidr_unique;
        cidr_duplicates += other.cidr_duplicates;
        public_ipv4 += other.public_ipv4;
        public_cidr += other.public_cidr;
        files_processed += other.files_processed;
        chunks_processed += other.chunks_processed;
        file_errors += other.file_errors;
        return *this;
    }
};

template <typename T>
class BoundedQueue {
public:
    explicit BoundedQueue(std::size_t capacity) : capacity_(std::max<std::size_t>(1, capacity)) {}

    bool push(T value) {
        std::unique_lock lock(mutex_);
        not_full_.wait(lock, [&] { return closed_ || queue_.size() < capacity_; });
        if (closed_) return false;
        queue_.push(std::move(value));
        not_empty_.notify_one();
        return true;
    }

    bool pop(T& value) {
        std::unique_lock lock(mutex_);
        not_empty_.wait(lock, [&] { return closed_ || !queue_.empty(); });
        if (queue_.empty()) return false;
        value = std::move(queue_.front());
        queue_.pop();
        not_full_.notify_one();
        return true;
    }

    void close() {
        std::lock_guard lock(mutex_);
        closed_ = true;
        not_empty_.notify_all();
        not_full_.notify_all();
    }

private:
    std::size_t capacity_;
    std::queue<T> queue_;
    std::mutex mutex_;
    std::condition_variable not_empty_;
    std::condition_variable not_full_;
    bool closed_{false};
};

struct NetworkRange {
    std::uint32_t first;
    std::uint32_t last;
};

constexpr std::uint32_t ip4(unsigned a, unsigned b, unsigned c, unsigned d) {
    return (static_cast<std::uint32_t>(a) << 24U) |
           (static_cast<std::uint32_t>(b) << 16U) |
           (static_cast<std::uint32_t>(c) << 8U) |
           static_cast<std::uint32_t>(d);
}

constexpr NetworkRange cidr_range(std::uint32_t address, unsigned prefix) {
    const std::uint32_t mask = prefix == 0 ? 0U : (0xFFFFFFFFU << (32U - prefix));
    return {address & mask, (address & mask) | ~mask};
}

// Mirrors Python 3.13 ipaddress._IPv4Constants private ranges and exceptions.
constexpr std::array<NetworkRange, 14> PRIVATE_RANGES{{
    {ip4(0,0,0,0), ip4(0,255,255,255)},
    {ip4(10,0,0,0), ip4(10,255,255,255)},
    {ip4(127,0,0,0), ip4(127,255,255,255)},
    {ip4(169,254,0,0), ip4(169,254,255,255)},
    {ip4(172,16,0,0), ip4(172,31,255,255)},
    {ip4(192,0,0,0), ip4(192,0,0,255)},
    {ip4(192,0,0,170), ip4(192,0,0,171)},
    {ip4(192,0,2,0), ip4(192,0,2,255)},
    {ip4(192,168,0,0), ip4(192,168,255,255)},
    {ip4(198,18,0,0), ip4(198,19,255,255)},
    {ip4(198,51,100,0), ip4(198,51,100,255)},
    {ip4(203,0,113,0), ip4(203,0,113,255)},
    {ip4(240,0,0,0), ip4(255,255,255,255)},
    {ip4(255,255,255,255), ip4(255,255,255,255)}
}};
constexpr std::array<std::uint32_t, 2> PRIVATE_EXCEPTIONS{{
    ip4(192,0,0,9), ip4(192,0,0,10)
}};
constexpr NetworkRange SHARED_RANGE = cidr_range(ip4(100,64,0,0), 10);

bool is_private_address(std::uint32_t address) {
    bool in_private = false;
    for (const auto& range : PRIVATE_RANGES) {
        if (address >= range.first && address <= range.last) {
            in_private = true;
            break;
        }
    }
    if (!in_private) return false;
    for (const auto exception : PRIVATE_EXCEPTIONS) {
        if (address == exception) return false;
    }
    return true;
}

bool is_global_address(std::uint32_t address) {
    const bool shared = address >= SHARED_RANGE.first && address <= SHARED_RANGE.last;
    return !shared && !is_private_address(address);
}

bool is_global_network(std::uint32_t first, std::uint32_t last) {
    const bool wholly_shared = first >= SHARED_RANGE.first && last <= SHARED_RANGE.last;
    if (wholly_shared) return false;

    bool wholly_private = false;
    for (const auto& range : PRIVATE_RANGES) {
        if (first >= range.first && last <= range.last) {
            wholly_private = true;
            break;
        }
    }
    if (!wholly_private) return true;

    // Python 3.13 IPv4Network.is_private exceptions: a network is not
    // private when either endpoint falls into one of these /32 exceptions.
    for (const auto exception : PRIVATE_EXCEPTIONS) {
        if ((first >= exception && first <= exception) ||
            (last >= exception && last <= exception)) return true;
    }
    return false;
}

struct ParsedIPv4 {
    std::uint32_t value{};
};

std::optional<ParsedIPv4> parse_ipv4(std::string_view text) {
    std::uint32_t result = 0;
    std::size_t pos = 0;
    for (int part = 0; part < 4; ++part) {
        const std::size_t start = pos;
        unsigned value = 0;
        while (pos < text.size() && text[pos] >= '0' && text[pos] <= '9' && pos - start < 3) {
            value = value * 10U + static_cast<unsigned>(text[pos] - '0');
            ++pos;
        }
        if (pos == start || value > 255U) return std::nullopt;
        if (pos - start > 1 && text[start] == '0') return std::nullopt;
        if (part != 3) {
            if (pos >= text.size() || text[pos] != '.') return std::nullopt;
            ++pos;
        }
        result = (result << 8U) | value;
    }
    if (pos != text.size()) return std::nullopt;
    return ParsedIPv4{result};
}

struct ParsedCIDR {
    std::uint32_t network{};
    unsigned prefix{};
    std::uint32_t first{};
    std::uint32_t last{};
};

std::optional<ParsedCIDR> parse_cidr(std::string_view text) {
    const auto slash = text.find('/');
    if (slash == std::string_view::npos || text.find('/', slash + 1) != std::string_view::npos) {
        return std::nullopt;
    }
    const auto address = parse_ipv4(text.substr(0, slash));
    if (!address) return std::nullopt;

    unsigned prefix = 0;
    const auto suffix = text.substr(slash + 1);
    if (suffix.empty() || suffix.size() > 2) return std::nullopt;
    for (char c : suffix) {
        if (c < '0' || c > '9') return std::nullopt;
        prefix = prefix * 10U + static_cast<unsigned>(c - '0');
    }
    if (prefix > 32U) return std::nullopt;

    const auto range = cidr_range(address->value, prefix);
    return ParsedCIDR{range.first, prefix, range.first, range.last};
}

bool boundary_char(char c) {
    const unsigned char u = static_cast<unsigned char>(c);
    return (u >= '0' && u <= '9') || (u >= 'a' && u <= 'f') ||
           (u >= 'A' && u <= 'F') || c == ':' || c == '.';
}

struct IPv4Row { std::uint32_t address; int is_global; };
struct CIDRRow { std::uint32_t network; int prefix; int is_global; };

struct Batch {
    enum class Kind { IPv4, CIDR } kind{Kind::IPv4};
    std::vector<IPv4Row> ipv4;
    std::vector<CIDRRow> cidr;
};

struct Task {
    enum class Kind { Text, JsonFile } kind;
    std::size_t file_id{};
    fs::path path;
    std::vector<std::string> lines;
};

struct Result {
    enum class Kind { Data, TaskDone, FileEnd, FileError, WorkerDone } kind;
    Batch batch;
    Stats stats;
    std::size_t file_id{};
    std::string error;
};

struct FileState {
    std::atomic<std::uint64_t> outstanding{0};
    std::atomic<bool> dispatched{false};
    std::atomic<bool> counted{false};
};

void maybe_mark_file_done(std::size_t id, FileState& state, BoundedQueue<Result>& results) {
    if (state.dispatched.load(std::memory_order_acquire) &&
        state.outstanding.load(std::memory_order_acquire) == 0) {
        bool expected = false;
        if (state.counted.compare_exchange_strong(expected, true)) {
            Result result;
            result.kind = Result::Kind::FileEnd;
            result.file_id = id;
            results.push(std::move(result));
        }
    }
}

void scan_text(std::string_view text, Stats& stats,
               std::vector<IPv4Row>& ipv4, std::vector<CIDRRow>& cidr,
               BoundedQueue<Result>& output, std::size_t batch_size) {
    std::size_t i = 0;
    while (i < text.size()) {
        if (i > 0 && boundary_char(text[i - 1])) {
            ++i;
            continue;
        }

        const std::size_t start = i;
        std::size_t p = i;
        bool valid_shape = true;

        for (int octet = 0; octet < 4; ++octet) {
            const std::size_t digit_start = p;
            while (p < text.size() && text[p] >= '0' && text[p] <= '9' && p - digit_start < 3) ++p;
            if (p == digit_start) { valid_shape = false; break; }
            if (octet != 3) {
                if (p >= text.size() || text[p] != '.') { valid_shape = false; break; }
                ++p;
            }
        }

        if (!valid_shape) {
            ++i;
            continue;
        }

        if (p < text.size() && text[p] == '/') {
            const std::size_t slash = p++;
            const std::size_t prefix_start = p;
            while (p < text.size() && text[p] >= '0' && text[p] <= '9') ++p;
            if (p == prefix_start || (p < text.size() && boundary_char(text[p])))
                p = slash; // Match Python's optional regex group backtracking.
        }

        if (p < text.size() && boundary_char(text[p])) {
            i = start + 1;
            continue;
        }

        const auto token = text.substr(start, p - start);
        ++stats.candidates;

        if (token.find('/') != std::string_view::npos) {
            const auto network = parse_cidr(token);
            if (!network) {
                ++stats.invalid;
            } else {
                cidr.push_back(CIDRRow{
                    network->network, static_cast<int>(network->prefix),
                    static_cast<int>(is_global_network(network->first, network->last))
                });
                ++stats.cidr_found;
                if (cidr.size() >= batch_size) {
                    Result result;
                    result.kind = Result::Kind::Data;
                    result.batch.kind = Batch::Kind::CIDR;
                    result.batch.cidr = std::move(cidr);
                    output.push(std::move(result));
                    cidr.clear();
                    cidr.reserve(batch_size);
                }
            }
        } else {
            const auto address = parse_ipv4(token);
            if (!address) {
                ++stats.invalid;
            } else {
                ipv4.push_back(IPv4Row{address->value, static_cast<int>(is_global_address(address->value))});
                ++stats.ipv4_found;
                if (ipv4.size() >= batch_size) {
                    Result result;
                    result.kind = Result::Kind::Data;
                    result.batch.kind = Batch::Kind::IPv4;
                    result.batch.ipv4 = std::move(ipv4);
                    output.push(std::move(result));
                    ipv4.clear();
                    ipv4.reserve(batch_size);
                }
            }
        }
        i = std::max(p, start + 1);
    }
}

class JsonDuplicateCollector final : public nlohmann::json_sax<Json> {
public:
    using DuplicateMap = std::unordered_map<std::string, std::size_t>;
    using DuplicateObjects = std::unordered_map<std::size_t, DuplicateMap>;

    bool null() override { return true; }
    bool boolean(bool) override { return true; }
    bool number_integer(number_integer_t) override { return true; }
    bool number_unsigned(number_unsigned_t) override { return true; }
    bool number_float(number_float_t, const string_t&) override { return true; }
    bool string(string_t&) override { return true; }
    bool binary(binary_t&) override { return true; }
    bool start_object(std::size_t) override {
        const std::size_t id = object_count_++;
        stack_.push_back(ObjectFrame{id, {}});
        return true;
    }
    bool key(string_t& value) override {
        if (stack_.empty()) return false;
        auto& entry = stack_.back().keys[value];
        ++entry.first;
        entry.second = entry.first;
        return true;
    }
    bool end_object() override {
        if (stack_.empty()) return false;
        auto frame = std::move(stack_.back());
        stack_.pop_back();
        DuplicateMap duplicates;
        for (const auto& [key, count_last] : frame.keys) {
            if (count_last.first > 1) duplicates.emplace(key, count_last.second);
        }
        if (!duplicates.empty()) duplicates_.emplace(frame.id, std::move(duplicates));
        return true;
    }
    bool start_array(std::size_t) override { return true; }
    bool end_array() override { return true; }
    bool parse_error(std::size_t, const std::string&, const nlohmann::detail::exception& ex) override {
        error_ = ex.what();
        return false;
    }
    const std::string& error() const { return error_; }
    const DuplicateObjects& duplicates() const { return duplicates_; }

private:
    struct ObjectFrame {
        std::size_t id;
        std::unordered_map<std::string, std::pair<std::size_t, std::size_t>> keys;
    };
    DuplicateObjects duplicates_;
    std::vector<ObjectFrame> stack_;
    std::size_t object_count_{};
    std::string error_;
};

class JsonSax final : public nlohmann::json_sax<Json> {
public:
    JsonSax(Stats& stats, std::vector<IPv4Row>& ipv4, std::vector<CIDRRow>& cidr,
            BoundedQueue<Result>& output, std::size_t batch_size,
            const JsonDuplicateCollector::DuplicateObjects& duplicates)
        : stats_(stats), ipv4_(ipv4), cidr_(cidr), output_(output),
          batch_size_(batch_size), duplicates_(duplicates) {}

    bool null() override { skip_next_value_ = false; return true; }
    bool boolean(bool) override { skip_next_value_ = false; return true; }
    bool number_integer(number_integer_t) override { skip_next_value_ = false; return true; }
    bool number_unsigned(number_unsigned_t) override { skip_next_value_ = false; return true; }
    bool number_float(number_float_t, const string_t&) override { skip_next_value_ = false; return true; }
    bool string(string_t& value) override {
        if (skip_next_value_) { skip_next_value_ = false; return true; }
        if (skip_depth_ == 0) scan_text(value, stats_, ipv4_, cidr_, output_, batch_size_);
        return true;
    }
    bool binary(binary_t&) override { skip_next_value_ = false; return true; }
    bool start_object(std::size_t) override {
        const bool skip_this = skip_next_value_;
        skip_next_value_ = false;
        object_stack_.push_back(ObjectFrame{next_object_id_++, {}});
        if (skip_depth_ > 0) ++skip_depth_;
        else if (skip_this) skip_depth_ = 1;
        return true;
    }
    bool key(string_t& value) override {
        if (skip_depth_ > 0 || object_stack_.empty()) return true;
        skip_next_value_ = false;
        const auto id = object_stack_.back().id;
        const auto object = duplicates_.find(id);
        if (object == duplicates_.end()) return true;
        const auto duplicate = object->second.find(value);
        if (duplicate != object->second.end()) {
            const auto occurrence = ++object_stack_.back().seen[value];
            skip_next_value_ = occurrence < duplicate->second;
        }
        return true;
    }
    bool end_object() override {
        if (object_stack_.empty()) return false;
        object_stack_.pop_back();
        if (skip_depth_ > 0) --skip_depth_;
        return true;
    }
    bool start_array(std::size_t) override {
        const bool skip_this = skip_next_value_;
        skip_next_value_ = false;
        if (skip_depth_ > 0) ++skip_depth_;
        else if (skip_this) skip_depth_ = 1;
        return true;
    }
    bool end_array() override {
        if (skip_depth_ > 0) --skip_depth_;
        return true;
    }
    bool parse_error(std::size_t, const std::string&, const nlohmann::detail::exception& ex) override {
        error_ = ex.what();
        return false;
    }
    const std::string& error() const { return error_; }

private:
    struct ObjectFrame {
        std::size_t id;
        std::unordered_map<std::string, std::size_t> seen;
    };
    Stats& stats_;
    std::vector<IPv4Row>& ipv4_;
    std::vector<CIDRRow>& cidr_;
    BoundedQueue<Result>& output_;
    std::size_t batch_size_;
    const JsonDuplicateCollector::DuplicateObjects& duplicates_;
    std::vector<ObjectFrame> object_stack_;
    std::size_t next_object_id_{};
    std::size_t skip_depth_{};
    bool skip_next_value_{};
    std::string error_;
};

void flush_worker_batches(Stats& stats, std::vector<IPv4Row>& ipv4,
                          std::vector<CIDRRow>& cidr, BoundedQueue<Result>& output) {
    if (!ipv4.empty()) {
        Result result;
        result.kind = Result::Kind::Data;
        result.batch.kind = Batch::Kind::IPv4;
        result.batch.ipv4 = std::move(ipv4);
        output.push(std::move(result));
        ipv4.clear();
    }
    if (!cidr.empty()) {
        Result result;
        result.kind = Result::Kind::Data;
        result.batch.kind = Batch::Kind::CIDR;
        result.batch.cidr = std::move(cidr);
        output.push(std::move(result));
        cidr.clear();
    }
    (void)stats;
}

void worker_loop(BoundedQueue<Task>& tasks, BoundedQueue<Result>& results,
                 std::vector<std::unique_ptr<FileState>>& file_states,
                 std::size_t batch_size) {
    Stats stats;
    std::vector<IPv4Row> ipv4;
    std::vector<CIDRRow> cidr;
    ipv4.reserve(batch_size);
    cidr.reserve(batch_size);

    Task task;
    while (tasks.pop(task)) {
        stats = {};
        bool failed = false;
        std::string error;

        try {
            if (task.kind == Task::Kind::Text) {
                for (const auto& line : task.lines) {
                    scan_text(line, stats, ipv4, cidr, results, batch_size);
                }
            } else {
                // First pass validates the complete document and records duplicate
                // object keys. Python json.load() keeps only the last value for a
                // repeated key; the second SAX pass suppresses earlier values.
                JsonDuplicateCollector collector;
                {
                    std::ifstream validation(task.path, std::ios::binary);
                    if (!validation) throw std::runtime_error("cannot open file");
                    if (!Json::sax_parse(validation, &collector))
                        throw std::runtime_error("JSON parse error: " + collector.error());
                }
                std::ifstream input(task.path, std::ios::binary);
                if (!input) throw std::runtime_error("cannot reopen file");
                JsonSax sax(stats, ipv4, cidr, results, batch_size, collector.duplicates());
                if (!Json::sax_parse(input, &sax))
                    throw std::runtime_error("JSON parse error: " + sax.error());
            }
        } catch (const std::exception& ex) {
            failed = true;
            error = ex.what();
        }

        flush_worker_batches(stats, ipv4, cidr, results);

        Result done;
        done.kind = Result::Kind::TaskDone;
        done.file_id = task.file_id;
        done.stats = stats;
        results.push(std::move(done));
        auto& state = *file_states.at(task.file_id);
        state.outstanding.fetch_sub(1, std::memory_order_acq_rel);
        maybe_mark_file_done(task.file_id, state, results);

        if (failed) {
            Result failure;
            failure.kind = Result::Kind::FileError;
            failure.file_id = task.file_id;
            failure.error = std::move(error);
            results.push(std::move(failure));
        }
    }

    Result done;
    done.kind = Result::Kind::WorkerDone;
    results.push(std::move(done));
}

std::vector<fs::path> find_files(const fs::path& source, const fs::path& output) {
    std::vector<fs::path> files;
    for (const auto& entry : fs::recursive_directory_iterator(source)) {
        if (!entry.is_regular_file()) continue;
        const auto path = entry.path();
        auto ext = path.extension().string();
        std::transform(ext.begin(), ext.end(), ext.begin(),
                       [](unsigned char c) { return static_cast<char>(std::tolower(c)); });
        if (ext != ".txt" && ext != ".json") continue;

        const auto relative = fs::relative(path, source);
        bool excluded = false;
        for (const auto& part : relative) {
            const auto name = part.string();
            if (name.rfind(".ip-normalizer-", 0) == 0) {
                excluded = true;
                break;
            }
        }
        if (excluded) continue;

        const auto resolved = fs::weakly_canonical(path);
        if (resolved == output || std::mismatch(output.begin(), output.end(),
                resolved.begin(), resolved.end()).first == output.end()) {
            continue;
        }
        files.push_back(path);
    }
    std::sort(files.begin(), files.end());
    return files;
}

void dispatch(const std::vector<fs::path>& files, BoundedQueue<Task>& tasks,
              BoundedQueue<Result>& results,
              std::vector<std::unique_ptr<FileState>>& file_states,
              std::size_t chunk_lines) {
    try {
        for (std::size_t id = 0; id < files.size(); ++id) {
            const auto& path = files[id];
            std::string ext = path.extension().string();
            std::transform(ext.begin(), ext.end(), ext.begin(),
                           [](unsigned char c) { return static_cast<char>(std::tolower(c)); });

            if (ext == ".json") {
                Task task;
                task.kind = Task::Kind::JsonFile;
                task.file_id = id;
                task.path = path;
                file_states[id]->outstanding.fetch_add(1, std::memory_order_relaxed);
                tasks.push(std::move(task));
            } else {
                std::ifstream input(path);
                if (!input) {
                    Result error;
                    error.kind = Result::Kind::FileError;
                    error.file_id = id;
                    error.error = "cannot open file";
                    results.push(std::move(error));
                } else {
                    std::vector<std::string> chunk;
                    chunk.reserve(chunk_lines);
                    std::string line;
                    while (std::getline(input, line)) {
                        chunk.push_back(std::move(line));
                        if (chunk.size() >= chunk_lines) {
                            Task task;
                            task.kind = Task::Kind::Text;
                            task.file_id = id;
                            task.lines = std::move(chunk);
                            file_states[id]->outstanding.fetch_add(1, std::memory_order_relaxed);
                            tasks.push(std::move(task));
                            chunk.clear();
                            chunk.reserve(chunk_lines);
                        }
                    }
                    if (!input.eof() && input.fail()) {
                        Result error;
                        error.kind = Result::Kind::FileError;
                        error.file_id = id;
                        error.error = "read error";
                        results.push(std::move(error));
                    }
                    // Match Python v3: always enqueue a final chunk, even when
                    // the file is empty or its line count is an exact multiple.
                    Task task;
                    task.kind = Task::Kind::Text;
                    task.file_id = id;
                    task.lines = std::move(chunk);
                    file_states[id]->outstanding.fetch_add(1, std::memory_order_relaxed);
                    tasks.push(std::move(task));
                }
            }

            file_states[id]->dispatched.store(true, std::memory_order_release);
            maybe_mark_file_done(id, *file_states[id], results);
        }
    } catch (const std::exception& ex) {
        Result error;
        error.kind = Result::Kind::FileError;
        error.error = std::string("dispatcher: ") + ex.what();
        results.push(std::move(error));
    }

    tasks.close();
}

class Database {
public:
    Database(const fs::path& path, int cache_mb) {
        if (sqlite3_open(path.string().c_str(), &db_) != SQLITE_OK) {
            const std::string error = db_ ? sqlite3_errmsg(db_) : "sqlite open failed";
            if (db_) sqlite3_close(db_);
            db_ = nullptr;
            throw std::runtime_error(error);
        }
        exec("PRAGMA journal_mode=OFF");
        exec("PRAGMA synchronous=OFF");
        exec("PRAGMA temp_store=FILE");
        exec("PRAGMA locking_mode=EXCLUSIVE");
        exec(("PRAGMA cache_size=-" + std::to_string(cache_mb * 1024)).c_str());
        exec("CREATE TABLE ipv4(address INTEGER PRIMARY KEY,is_global INTEGER NOT NULL)");
        exec("CREATE TABLE cidr(network INTEGER NOT NULL,prefix INTEGER NOT NULL,is_global INTEGER NOT NULL,PRIMARY KEY(network,prefix)) WITHOUT ROWID");
        check(sqlite3_prepare_v2(db_, "INSERT OR IGNORE INTO ipv4(address,is_global) VALUES(?,?)", -1, &ipv4_stmt_, nullptr));
        check(sqlite3_prepare_v2(db_, "INSERT OR IGNORE INTO cidr(network,prefix,is_global) VALUES(?,?,?)", -1, &cidr_stmt_, nullptr));
        exec("BEGIN");
    }

    ~Database() {
        if (ipv4_stmt_) sqlite3_finalize(ipv4_stmt_);
        if (cidr_stmt_) sqlite3_finalize(cidr_stmt_);
        if (db_) sqlite3_close(db_);
    }

    void insert(const Batch& batch, Stats& stats) {
        if (batch.kind == Batch::Kind::IPv4) {
            for (const auto& row : batch.ipv4) {
                sqlite3_reset(ipv4_stmt_);
                sqlite3_clear_bindings(ipv4_stmt_);
                sqlite3_bind_int64(ipv4_stmt_, 1, static_cast<sqlite3_int64>(row.address));
                sqlite3_bind_int(ipv4_stmt_, 2, row.is_global);
                check(sqlite3_step(ipv4_stmt_));
                if (sqlite3_changes(db_) == 1) ++stats.ipv4_unique;
                else ++stats.ipv4_duplicates;
            }
        } else {
            for (const auto& row : batch.cidr) {
                sqlite3_reset(cidr_stmt_);
                sqlite3_clear_bindings(cidr_stmt_);
                sqlite3_bind_int64(cidr_stmt_, 1, static_cast<sqlite3_int64>(row.network));
                sqlite3_bind_int(cidr_stmt_, 2, row.prefix);
                sqlite3_bind_int(cidr_stmt_, 3, row.is_global);
                check(sqlite3_step(cidr_stmt_));
                if (sqlite3_changes(db_) == 1) ++stats.cidr_unique;
                else ++stats.cidr_duplicates;
            }
        }
    }

    void commit() { exec("COMMIT"); in_transaction_ = false; }
    void begin() { exec("BEGIN"); in_transaction_ = true; }
    void close() {
        if (in_transaction_) commit();
        if (ipv4_stmt_) { sqlite3_finalize(ipv4_stmt_); ipv4_stmt_ = nullptr; }
        if (cidr_stmt_) { sqlite3_finalize(cidr_stmt_); cidr_stmt_ = nullptr; }
        if (db_) {
            const int rc = sqlite3_close(db_);
            if (rc != SQLITE_OK) throw std::runtime_error("SQLite close failed");
            db_ = nullptr;
        }
    }

    std::uint64_t count_global(const char* table) {
        const std::string sql = std::string("SELECT COUNT(*) FROM ") + table + " WHERE is_global=1";
        sqlite3_stmt* stmt = nullptr;
        check(sqlite3_prepare_v2(db_, sql.c_str(), -1, &stmt, nullptr));
        const int rc = sqlite3_step(stmt);
        if (rc != SQLITE_ROW) {
            sqlite3_finalize(stmt);
            check(rc);
        }
        const auto count = static_cast<std::uint64_t>(sqlite3_column_int64(stmt, 0));
        sqlite3_finalize(stmt);
        return count;
    }

    void write_ipv4(const fs::path& path, bool public_only) {
        const char* sql = public_only
            ? "SELECT address FROM ipv4 WHERE is_global=1 ORDER BY address"
            : "SELECT address FROM ipv4 ORDER BY address";
        sqlite3_stmt* stmt = nullptr;
        check(sqlite3_prepare_v2(db_, sql, -1, &stmt, nullptr));
        std::ofstream out(path);
        if (!out) { sqlite3_finalize(stmt); throw std::runtime_error("cannot write " + path.string()); }
        int rc = SQLITE_OK;
        while ((rc = sqlite3_step(stmt)) == SQLITE_ROW) {
            const auto value = static_cast<std::uint32_t>(sqlite3_column_int64(stmt, 0));
            out << ((value >> 24U) & 255U) << '.' << ((value >> 16U) & 255U) << '.'
                << ((value >> 8U) & 255U) << '.' << (value & 255U) << '\n';
        }
        if (rc != SQLITE_DONE) { sqlite3_finalize(stmt); check(rc); }
        out.flush();
        if (!out) { sqlite3_finalize(stmt); throw std::runtime_error("write failed: " + path.string()); }
        sqlite3_finalize(stmt);
    }

    void write_cidr(const fs::path& path, bool public_only) {
        const char* sql = public_only
            ? "SELECT network,prefix FROM cidr WHERE is_global=1 ORDER BY network,prefix"
            : "SELECT network,prefix FROM cidr ORDER BY network,prefix";
        sqlite3_stmt* stmt = nullptr;
        check(sqlite3_prepare_v2(db_, sql, -1, &stmt, nullptr));
        std::ofstream out(path);
        if (!out) { sqlite3_finalize(stmt); throw std::runtime_error("cannot write " + path.string()); }
        int rc = SQLITE_OK;
        while ((rc = sqlite3_step(stmt)) == SQLITE_ROW) {
            const auto value = static_cast<std::uint32_t>(sqlite3_column_int64(stmt, 0));
            const unsigned prefix = static_cast<unsigned>(sqlite3_column_int(stmt, 1));
            const unsigned octets[4] = {
                (value >> 24U) & 255U, (value >> 16U) & 255U,
                (value >> 8U) & 255U, value & 255U
            };
            out << octets[0] << '.' << octets[1] << '.' << octets[2] << '.' << octets[3]
                << '/' << prefix << '\n';
        }
        if (rc != SQLITE_DONE) { sqlite3_finalize(stmt); check(rc); }
        out.flush();
        if (!out) { sqlite3_finalize(stmt); throw std::runtime_error("write failed: " + path.string()); }
        sqlite3_finalize(stmt);
    }

private:
    sqlite3* db_{};
    sqlite3_stmt* ipv4_stmt_{};
    sqlite3_stmt* cidr_stmt_{};
    bool in_transaction_{true};

    void check(int rc) {
        if (rc != SQLITE_OK && rc != SQLITE_DONE) {
            throw std::runtime_error(db_ ? sqlite3_errmsg(db_) : "SQLite error");
        }
    }
    void exec(const char* sql) {
        char* error = nullptr;
        const int rc = sqlite3_exec(db_, sql, nullptr, nullptr, &error);
        if (rc != SQLITE_OK) {
            std::string message = error ? error : sqlite3_errmsg(db_);
            sqlite3_free(error);
            throw std::runtime_error(message);
        }
    }
};

void write_stats(const fs::path& path, const Stats& stats, std::size_t file_count,
                 std::size_t workers, double elapsed) {
    std::ofstream out(path);
    if (!out) throw std::runtime_error("cannot write stats file");
    out << "IP Normalizer " << VERSION << "\n"
        << "Generated: " << [] {
            const auto now = std::chrono::system_clock::now();
            const auto since_epoch = now.time_since_epoch();
            const auto whole_seconds = std::chrono::duration_cast<std::chrono::seconds>(since_epoch);
            const auto micros = std::chrono::duration_cast<std::chrono::microseconds>(
                since_epoch - whole_seconds).count();
            const auto time = static_cast<std::time_t>(whole_seconds.count());
            std::tm tm{};
#if defined(_WIN32)
            gmtime_s(&tm, &time);
#else
            gmtime_r(&time, &tm);
#endif
            char buffer[32]{};
            std::strftime(buffer, sizeof(buffer), "%Y-%m-%dT%H:%M:%S", &tm);
            std::ostringstream timestamp;
            timestamp << buffer << '.' << std::setw(6) << std::setfill('0')
                      << micros << "+00:00";
            return timestamp.str();
        }() << "\n"
        << "Elapsed seconds: " << std::fixed << std::setprecision(2) << elapsed
        << std::defaultfloat << "\n"
        << "Workers: " << workers << "\n\n"
        << "Files found: " << file_count << "\n"
        << "Files processed: " << stats.files_processed << "\n"
        << "Chunks processed: " << stats.chunks_processed << "\n"
        << "File errors: " << stats.file_errors << "\n"
        << "Candidates: " << stats.candidates << "\n\n"
        << "[IPv4]\n"
        << "Found: " << stats.ipv4_found << "\n"
        << "Unique: " << stats.ipv4_unique << "\n"
        << "Duplicates: " << stats.ipv4_duplicates << "\n\n"
        << "[CIDR]\n"
        << "Found: " << stats.cidr_found << "\n"
        << "Unique: " << stats.cidr_unique << "\n"
        << "Duplicates: " << stats.cidr_duplicates << "\n\n"
        << "[Validation]\n"
        << "Invalid: " << stats.invalid << "\n\n"
        << "[Public IPv4]\n"
        << "Global: " << stats.public_ipv4 << "\n\n"
        << "[Public CIDR]\n"
        << "Global: " << stats.public_cidr << "\n";
    out.flush();
    if (!out) throw std::runtime_error("write failed: " + path.string());
}

void self_test() {
    const auto a = parse_ipv4("192.0.2.1");
    if (!a || a->value != ip4(192,0,2,1)) throw std::runtime_error("IPv4 parser test failed");
    if (parse_ipv4("256.1.1.1")) throw std::runtime_error("IPv4 range test failed");
    const auto c = parse_cidr("192.0.2.129/24");
    if (!c || c->network != ip4(192,0,2,0) || c->prefix != 24) throw std::runtime_error("CIDR normalization test failed");
    if (is_global_address(ip4(8,8,8,8)) != true) throw std::runtime_error("global IPv4 test failed");
    if (is_global_address(ip4(10,0,0,1)) != false) throw std::runtime_error("private IPv4 test failed");
    if (is_global_address(ip4(100,64,0,1)) != false) throw std::runtime_error("shared IPv4 test failed");
    if (is_global_address(ip4(192,0,0,9)) != true) throw std::runtime_error("Python exception range test failed");
    const auto c1 = parse_cidr("192.0.0.9/31");
    const auto c2 = parse_cidr("192.0.0.8/30");
    if (!c1 || !is_global_network(c1->first, c1->last))
        throw std::runtime_error("Python IPv4Network exception test failed");
    if (!c2 || is_global_network(c2->first, c2->last))
        throw std::runtime_error("Python IPv4Network private range test failed");
    Stats scan_stats;
    std::vector<IPv4Row> scan_ipv4;
    std::vector<CIDRRow> scan_cidr;
    BoundedQueue<Result> scan_queue(2);
    scan_text("8.8.8.8 10.0.0.1 192.0.0.9/31 1.2.3.4/999 001.002.003.004",
              scan_stats, scan_ipv4, scan_cidr, scan_queue, 100);
    if (scan_stats.ipv4_found != 2 || scan_stats.cidr_found != 1 ||
        scan_stats.invalid != 2 || scan_stats.candidates != 5)
        throw std::runtime_error("text scanner validation test failed");

    if (parse_ipv4("001.002.003.004"))
        throw std::runtime_error("IPv4 leading-zero validation test failed");

    if (parse_cidr("1.2.3.4/999"))
        throw std::runtime_error("CIDR prefix range test failed");
    std::cout << "Self-tests passed\n";
}

void print_help() {
    std::cout <<
        "IP Normalizer " << VERSION << "\n"
        "Usage: ip-normalizer [DIRECTORY] [-o OUTPUT] [options]\n\n"
        "Options:\n"
        "  -o, --output DIR       Output directory (default: ./output)\n"
        "  -w, --workers N        Worker threads (default: 4)\n"
        "      --batch-size N     SQLite batch size (default: 5000)\n"
        "      --chunk-lines N    TXT lines per task (default: 1000)\n"
        "      --queue-capacity N Bounded queue capacity (default: 16)\n"
        "      --cache-size-mb N  SQLite cache MiB (default: 32)\n"
        "      --self-test        Run built-in tests\n"
        "  -h, --help             Show this help\n";
}

std::size_t parse_size(const std::string& value, const char* name) {
    std::size_t parsed{};
    const auto result = std::from_chars(value.data(), value.data() + value.size(), parsed);
    if (result.ec != std::errc{} || result.ptr != value.data() + value.size() || parsed == 0) {
        throw std::runtime_error(std::string("invalid value for ") + name);
    }
    return parsed;
}

int main(int argc, char** argv) {
    try {
        if (argc == 2 && std::string_view(argv[1]) == "--self-test") {
            self_test();
            return 0;
        }

        Config config;
        for (int i = 1; i < argc; ++i) {
            const std::string arg = argv[i];
            auto next = [&](const char* name) -> std::string {
                if (i + 1 >= argc) throw std::runtime_error(std::string("missing value for ") + name);
                return argv[++i];
            };
            if (arg == "-h" || arg == "--help") { print_help(); return 0; }
            else if (arg == "-o" || arg == "--output") config.output = next("--output");
            else if (arg == "-w" || arg == "--workers") config.workers = parse_size(next("--workers"), "--workers");
            else if (arg == "--batch-size") config.batch_size = parse_size(next("--batch-size"), "--batch-size");
            else if (arg == "--chunk-lines") config.chunk_lines = parse_size(next("--chunk-lines"), "--chunk-lines");
            else if (arg == "--queue-capacity") config.queue_capacity = parse_size(next("--queue-capacity"), "--queue-capacity");
            else if (arg == "--cache-size-mb") config.cache_size_mb = static_cast<int>(parse_size(next("--cache-size-mb"), "--cache-size-mb"));
            else if (!arg.empty() && arg[0] == '-') throw std::runtime_error("unknown option: " + arg);
            else config.input = arg;
        }

        config.input = fs::weakly_canonical(fs::absolute(config.input));
        config.output = fs::weakly_canonical(fs::absolute(config.output));
        if (!fs::is_directory(config.input)) throw std::runtime_error("input directory does not exist");
        if (config.input == config.output) throw std::runtime_error("output directory must differ from input");
        fs::create_directories(config.output);
        config.output = fs::weakly_canonical(config.output);

        const auto files = find_files(config.input, config.output);
        const auto workers = std::min(config.workers, std::max<std::size_t>(1, files.size()));

        std::cout << "IP Normalizer " << VERSION << "\n"
                  << "[*] Source: " << config.input << "\n"
                  << "[*] Output: " << config.output << "\n"
                  << "[*] Files found: " << files.size() << "\n"
                  << "[*] Workers: " << workers << "\n"
                  << "[*] Queue capacity: " << config.queue_capacity << "\n";

        const auto started = Clock::now();
        const std::array<std::string, 5> names{
            "ipv4.txt", "ipv4-cidr.txt", "ipv4-public.txt",
            "ipv4-public-cidr.txt", "stats.txt"
        };

        const auto nonce = std::to_string(
            std::chrono::steady_clock::now().time_since_epoch().count());
        const auto temp_dir = config.output / (".ip-normalizer-" + nonce);
        fs::create_directories(temp_dir);
        const auto temp_db = temp_dir / "normalized.sqlite3";
        const auto final_db = config.output / "normalized.sqlite3";

        try {
            Database database(temp_db, config.cache_size_mb);
            Stats total;

            BoundedQueue<Task> tasks(config.queue_capacity);
            BoundedQueue<Result> results(config.queue_capacity);
            std::vector<std::unique_ptr<FileState>> file_states;
            file_states.reserve(files.size());
            for (std::size_t i = 0; i < files.size(); ++i)
                file_states.push_back(std::make_unique<FileState>());

            std::vector<std::thread> pool;
            pool.reserve(workers);
            for (std::size_t i = 0; i < workers; ++i) {
                pool.emplace_back(worker_loop, std::ref(tasks), std::ref(results),
                                  std::ref(file_states), config.batch_size);
            }
            std::thread dispatcher(dispatch, std::cref(files), std::ref(tasks),
                                   std::ref(results), std::ref(file_states), config.chunk_lines);

            std::size_t workers_done = 0;
            std::size_t batches = 0;
            auto last_progress = Clock::now();
            Result result;
            while (workers_done < workers) {
                if (!results.pop(result)) break;
                switch (result.kind) {
                    case Result::Kind::Data:
                        database.insert(result.batch, total);
                        if (++batches >= 32) {
                            database.commit();
                            database.begin();
                            batches = 0;
                        }
                        break;
                    case Result::Kind::TaskDone:
                        total += result.stats;
                        ++total.chunks_processed;
                        break;
                    case Result::Kind::FileEnd:
                        ++total.files_processed;
                        break;
                    case Result::Kind::FileError:
                        ++total.file_errors;
                        std::cerr << "[ERROR] "
                                  << (result.file_id < files.size() ? files[result.file_id].string() : "dispatcher")
                                  << ": " << result.error << "\n";
                        break;
                    case Result::Kind::WorkerDone:
                        ++workers_done;
                        break;
                }

                const auto now = Clock::now();
                if (now - last_progress >= std::chrono::seconds(5)) {
                    std::cout << "[*] Files completed: " << total.files_processed << "/" << files.size()
                              << " | Chunks: " << total.chunks_processed
                              << " | IPv4 unique: " << total.ipv4_unique
                              << " | CIDR unique: " << total.cidr_unique << "\n" << std::flush;
                    last_progress = now;
                }
            }

            dispatcher.join();
            for (auto& thread : pool) thread.join();
            if (total.file_errors != 0) {
                throw std::runtime_error("input errors occurred; previous output was preserved");
            }

            database.commit();
            total.public_ipv4 = database.count_global("ipv4");
            total.public_cidr = database.count_global("cidr");

            const auto elapsed = std::chrono::duration<double>(Clock::now() - started).count();
            const std::array<fs::path, 5> temp_outputs{
                temp_dir / "ipv4.txt",
                temp_dir / "ipv4-cidr.txt",
                temp_dir / "ipv4-public.txt",
                temp_dir / "ipv4-public-cidr.txt",
                temp_dir / "stats.txt"
            };

            database.write_ipv4(temp_outputs[0], false);
            database.write_cidr(temp_outputs[1], false);
            database.write_ipv4(temp_outputs[2], true);
            database.write_cidr(temp_outputs[3], true);
            write_stats(temp_outputs[4], total, files.size(), workers, elapsed);
            database.close();

            // Stage rollback links before publishing anything. The temporary
            // directory is inside output, so hard links stay on the same filesystem
            // and do not duplicate large output/DB contents.
            const std::array<fs::path, 6> staged_outputs{
                temp_outputs[0], temp_outputs[1], temp_outputs[2],
                temp_outputs[3], temp_outputs[4], temp_db
            };
            const std::array<fs::path, 6> final_outputs{
                config.output / names[0], config.output / names[1],
                config.output / names[2], config.output / names[3],
                config.output / names[4], final_db
            };
            const std::array<std::string, 6> backup_names{
                names[0], names[1], names[2], names[3], names[4], "normalized.sqlite3"
            };
            const auto backup_dir = temp_dir / "backup";
            fs::create_directories(backup_dir);
            std::array<bool, 6> had_previous{};
            std::array<bool, 6> published{};
            for (std::size_t i = 0; i < final_outputs.size(); ++i) {
                if (fs::exists(final_outputs[i])) {
                    fs::create_hard_link(final_outputs[i], backup_dir / backup_names[i]);
                    had_previous[i] = true;
                }
            }

            try {
                // The database is renamed last and acts as the completed-generation marker.
                for (std::size_t i = 0; i < final_outputs.size(); ++i) {
                    fs::rename(staged_outputs[i], final_outputs[i]);
                    published[i] = true;
                }
            } catch (...) {
                for (std::size_t reverse = final_outputs.size(); reverse > 0; --reverse) {
                    const std::size_t i = reverse - 1;
                    if (!published[i]) continue;
                    if (had_previous[i])
                        fs::rename(backup_dir / backup_names[i], final_outputs[i]);
                    else
                        fs::remove(final_outputs[i]);
                }
                throw;
            }

            std::cout << "\n========== RESULT ==========\n"
                      << "Files found:       " << files.size() << "\n"
                      << "Files processed:   " << total.files_processed << "\n"
                      << "Chunks processed:  " << total.chunks_processed << "\n"
                      << "IPv4 found:        " << total.ipv4_found << "\n"
                      << "IPv4 unique:       " << total.ipv4_unique << "\n"
                      << "IPv4 duplicates:   " << total.ipv4_duplicates << "\n"
                      << "CIDR found:        " << total.cidr_found << "\n"
                      << "CIDR unique:       " << total.cidr_unique << "\n"
                      << "CIDR duplicates:   " << total.cidr_duplicates << "\n"
                      << "Public IPv4:       " << total.public_ipv4 << "\n"
                      << "Public CIDR:       " << total.public_cidr << "\n"
                      << "Invalid:           " << total.invalid << "\n"
                      << "Elapsed:           " << elapsed << " seconds\n"
                      << "Output:            " << config.output << "\n"
                      << "Database:          " << final_db << "\n"
                      << "============================\n";
        } catch (...) {
            std::error_code cleanup_error;
            fs::remove_all(temp_dir, cleanup_error);
            throw;
        }
        std::error_code cleanup_error;
        fs::remove_all(temp_dir, cleanup_error);
        if (cleanup_error)
            std::cerr << "[WARN] temporary directory cleanup failed: " << cleanup_error.message() << "\n";
        return 0;
    } catch (const std::exception& ex) {
        std::cerr << "[FATAL] " << ex.what() << "\n";
        return 1;
    }
}
