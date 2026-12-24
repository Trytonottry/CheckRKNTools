cmake_minimum_required(VERSION 3.20)
project(ip_normalizer VERSION 3.1.0 LANGUAGES CXX)

set(CMAKE_CXX_STANDARD 20)
set(CMAKE_CXX_STANDARD_REQUIRED ON)
set(CMAKE_CXX_EXTENSIONS OFF)

find_package(SQLite3 REQUIRED)
find_package(Threads REQUIRED)
find_package(nlohmann_json 3.10 REQUIRED)

add_executable(ip-normalizer
    src/main.cpp
)
target_link_libraries(ip-normalizer PRIVATE
    SQLite::SQLite3
    Threads::Threads
    nlohmann_json::nlohmann_json
)
target_compile_options(ip-normalizer PRIVATE
    $<$<CXX_COMPILER_ID:GNU,Clang>:-Wall;-Wextra;-Wpedantic;-Wconversion;-Wshadow>
)

enable_testing()
add_test(NAME self-test COMMAND ip-normalizer --self-test)
