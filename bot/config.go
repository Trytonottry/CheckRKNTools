package main

import (
	"bytes"
	"flag"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

type Config struct {
	Token            string
	Admins           []int64
	IPsFile          string
	CheckerBin       string
	ReportDir        string
	Ports            string
	Domain           string
	ControlDomain    string
	SpeedURL         string
	SpeedControlURL  string
	ProbeTimeout     time.Duration
	RunTimeout       time.Duration
	Workers          int
	Throttle         bool
	DPI              bool
	RDNS             bool
	Whois            bool
	ThrottleSamples  int
	ThrottleInterval time.Duration
	Interval         time.Duration
	Cooldown         time.Duration
	MaxIPs           int
	DBURL            string
	ConfigPath       string

	Notify     bool
	ReportFile string
}

type telegramFileConfig struct {
	Token  string  `yaml:"token"`
	Admins []int64 `yaml:"admins"`
}

type filesFileConfig struct {
	IPsFile    string `yaml:"ips_file"`
	CheckerBin string `yaml:"checker_bin"`
	ReportDir  string `yaml:"report_dir"`
}

type checkerFileConfig struct {
	Ports            string `yaml:"ports"`
	TargetDomain     string `yaml:"target_domain"`
	ControlDomain    string `yaml:"control_domain"`
	SpeedURL         string `yaml:"speed_url"`
	SpeedControlURL  string `yaml:"speed_control_url"`
	ProbeTimeout     string `yaml:"probe_timeout"`
	RunTimeout       string `yaml:"run_timeout"`
	Workers          int    `yaml:"workers"`
	Throttle         bool   `yaml:"throttle"`
	DPI              bool   `yaml:"dpi"`
	RDNS             bool   `yaml:"rdns"`
	Whois            bool   `yaml:"whois"`
	ThrottleSamples  int    `yaml:"throttle_samples"`
	ThrottleInterval string `yaml:"throttle_interval"`
}

type schedulerFileConfig struct {
	Interval string `yaml:"interval"`
	Cooldown string `yaml:"cooldown"`
	MaxIPs   int    `yaml:"max_ips"`
}

type databaseFileConfig struct {
	URL string `yaml:"url"`
}

type serverFileConfig struct {
	ListenAddr  string `yaml:"listen_addr"`
	PublicURL   string `yaml:"public_url"`
	MetricsAddr string `yaml:"metrics_listen_addr"`
}

// jobSchedulerFileConfig is parsed by the control-plane server. The bot keeps
// the fields here solely so its strict YAML decoder accepts the shared config.
type jobSchedulerFileConfig struct {
	Enabled          bool     `yaml:"enabled"`
	TargetFile       string   `yaml:"target_file"`
	TargetList       string   `yaml:"target_list"`
	TimesUTC         []string `yaml:"times_utc"`
	Profile          string   `yaml:"profile"`
	Ports            []int    `yaml:"ports"`
	Domain           string   `yaml:"domain"`
	ControlDomain    string   `yaml:"control_domain"`
	SpeedURL         string   `yaml:"speed_url"`
	SpeedControlURL  string   `yaml:"speed_control_url"`
	Timeout          string   `yaml:"timeout"`
	Workers          int      `yaml:"workers"`
	ThrottleSamples  int      `yaml:"throttle_samples"`
	ThrottleInterval string   `yaml:"throttle_interval"`
	RunTimeout       string   `yaml:"run_timeout"`
}

type datasetRefreshFileConfig struct {
	Enabled  bool     `yaml:"enabled"`
	Interval string   `yaml:"interval"`
	Sources  []string `yaml:"sources"`
}

type fileConfig struct {
	Telegram       telegramFileConfig       `yaml:"telegram"`
	Files          filesFileConfig          `yaml:"files"`
	Checker        checkerFileConfig        `yaml:"checker"`
	Scheduler      schedulerFileConfig      `yaml:"scheduler"`
	Database       databaseFileConfig       `yaml:"database"`
	Server         serverFileConfig         `yaml:"server"`
	JobScheduler   jobSchedulerFileConfig   `yaml:"job_scheduler"`
	DatasetRefresh datasetRefreshFileConfig `yaml:"dataset_refresh"`
}

func defaultFileConfig() fileConfig {
	return fileConfig{
		Files: filesFileConfig{
			IPsFile: "ips.txt", CheckerBin: "./ip_checker", ReportDir: "reports",
		},
		Checker: checkerFileConfig{
			Ports: "443", TargetDomain: "youtube.com", ProbeTimeout: "3s",
			RunTimeout: "15m", Workers: 20, Throttle: true, DPI: true,
			RDNS: true, Whois: false, ThrottleSamples: 5, ThrottleInterval: "50ms",
		},
		Scheduler: schedulerFileConfig{
			Interval: "12h", Cooldown: "2m", MaxIPs: 500,
		},
	}
}

func configPathFromArgs(args []string) string {
	path := "config.yaml"
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "-config" || arg == "--config":
			if i+1 < len(args) {
				path = args[i+1]
				i++
			}
		case strings.HasPrefix(arg, "-config="):
			path = strings.TrimPrefix(arg, "-config=")
		case strings.HasPrefix(arg, "--config="):
			path = strings.TrimPrefix(arg, "--config=")
		}
	}
	return path
}

func parseConfigDuration(name, value string) (time.Duration, error) {
	d, err := time.ParseDuration(value)
	if err != nil {
		return 0, fmt.Errorf("%s: invalid duration %q: %w", name, value, err)
	}
	return d, nil
}

func LoadConfig() (*Config, error) {
	configPath := configPathFromArgs(os.Args[1:])
	data, err := os.ReadFile(configPath)
	if err != nil {
		return nil, fmt.Errorf("read config %q: %w (copy config.example.yaml to config.yaml)", configPath, err)
	}

	fileCfg := defaultFileConfig()
	decoder := yaml.NewDecoder(bytes.NewReader(data))
	decoder.KnownFields(true)
	if err := decoder.Decode(&fileCfg); err != nil {
		return nil, fmt.Errorf("parse config %q: %w", configPath, err)
	}

	cfg := &Config{
		Token:           fileCfg.Telegram.Token,
		Admins:          append([]int64(nil), fileCfg.Telegram.Admins...),
		IPsFile:         fileCfg.Files.IPsFile,
		CheckerBin:      fileCfg.Files.CheckerBin,
		ReportDir:       fileCfg.Files.ReportDir,
		Ports:           fileCfg.Checker.Ports,
		Domain:          fileCfg.Checker.TargetDomain,
		ControlDomain:   fileCfg.Checker.ControlDomain,
		SpeedURL:        fileCfg.Checker.SpeedURL,
		SpeedControlURL: fileCfg.Checker.SpeedControlURL,
		Workers:         fileCfg.Checker.Workers,
		Throttle:        fileCfg.Checker.Throttle,
		DPI:             fileCfg.Checker.DPI,
		RDNS:            fileCfg.Checker.RDNS,
		Whois:           fileCfg.Checker.Whois,
		ThrottleSamples: fileCfg.Checker.ThrottleSamples,
		ConfigPath:      configPath,
		DBURL:           strings.TrimSpace(os.ExpandEnv(fileCfg.Database.URL)),
	}

	if cfg.ProbeTimeout, err = parseConfigDuration("checker.probe_timeout", fileCfg.Checker.ProbeTimeout); err != nil {
		return nil, err
	}
	if cfg.RunTimeout, err = parseConfigDuration("checker.run_timeout", fileCfg.Checker.RunTimeout); err != nil {
		return nil, err
	}
	if cfg.ThrottleInterval, err = parseConfigDuration("checker.throttle_interval", fileCfg.Checker.ThrottleInterval); err != nil {
		return nil, err
	}
	if cfg.Interval, err = parseConfigDuration("scheduler.interval", fileCfg.Scheduler.Interval); err != nil {
		return nil, err
	}
	if cfg.Cooldown, err = parseConfigDuration("scheduler.cooldown", fileCfg.Scheduler.Cooldown); err != nil {
		return nil, err
	}
	cfg.MaxIPs = fileCfg.Scheduler.MaxIPs

	var adminsRaw []string
	for _, id := range cfg.Admins {
		adminsRaw = append(adminsRaw, strconv.FormatInt(id, 10))
	}
	adminsValue := strings.Join(adminsRaw, ",")

	flag.StringVar(&cfg.ConfigPath, "config", configPath, "Путь к YAML-конфигурации")
	flag.StringVar(&cfg.Token, "token", cfg.Token, "Токен Telegram-бота")
	flag.StringVar(&adminsValue, "admins", adminsValue, "Разрешённые user ID через запятую")
	flag.StringVar(&cfg.IPsFile, "ips", cfg.IPsFile, "Файл со списком IP")
	flag.StringVar(&cfg.CheckerBin, "bin", cfg.CheckerBin, "Путь к бинарнику чекера")
	flag.StringVar(&cfg.ReportDir, "reports", cfg.ReportDir, "Каталог отчётов")
	flag.StringVar(&cfg.Ports, "ports", cfg.Ports, "Порты")
	flag.StringVar(&cfg.DBURL, "db-url", cfg.DBURL, "PostgreSQL/TimescaleDB connection string")
	flag.StringVar(&cfg.Domain, "domain", cfg.Domain, "Домен для DPI-теста")
	flag.DurationVar(&cfg.ProbeTimeout, "probe-timeout", cfg.ProbeTimeout, "Таймаут пробы")
	flag.DurationVar(&cfg.RunTimeout, "run-timeout", cfg.RunTimeout, "Таймаут всего прогона")
	flag.IntVar(&cfg.Workers, "workers", cfg.Workers, "Количество параллельных проверок")
	flag.BoolVar(&cfg.Throttle, "throttle", cfg.Throttle, "Анализ троттлинга")
	flag.BoolVar(&cfg.DPI, "dpi", cfg.DPI, "Анализ DPI/uTLS")
	flag.BoolVar(&cfg.RDNS, "rdns", cfg.RDNS, "Reverse DNS")
	flag.BoolVar(&cfg.Whois, "whois", cfg.Whois, "Whois-запросы")
	flag.IntVar(&cfg.ThrottleSamples, "throttle-samples", cfg.ThrottleSamples, "Количество TCP-замеров")
	flag.DurationVar(&cfg.ThrottleInterval, "throttle-interval", cfg.ThrottleInterval, "Интервал между TCP-замерами")
	flag.DurationVar(&cfg.Interval, "interval", cfg.Interval, "Период автопроверки (0 = выкл)")
	flag.DurationVar(&cfg.Cooldown, "cooldown", cfg.Cooldown, "Минимальный интервал между /check")
	flag.IntVar(&cfg.MaxIPs, "max-ips", cfg.MaxIPs, "Максимум IP в списке")
	flag.BoolVar(&cfg.Notify, "notify", false, "One-shot: проверка + рассылка, затем выход")
	flag.StringVar(&cfg.ReportFile, "report-file", "", "One-shot: отправить готовый JSON-отчёт")
	flag.Parse()

	cfg.Token = strings.TrimSpace(cfg.Token)
	cfg.Admins = nil
	for _, raw := range strings.Split(adminsValue, ",") {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		id, parseErr := strconv.ParseInt(raw, 10, 64)
		if parseErr != nil {
			return nil, fmt.Errorf("invalid Telegram admin ID %q: %w", raw, parseErr)
		}
		cfg.Admins = append(cfg.Admins, id)
	}

	if cfg.Token == "" {
		return nil, fmt.Errorf("не задан telegram.token в %s или флаг -token", cfg.ConfigPath)
	}
	if len(cfg.Admins) == 0 {
		return nil, fmt.Errorf("не задан whitelist: telegram.admins или -admins")
	}
	if cfg.Workers < 1 || cfg.MaxIPs < 1 || cfg.ThrottleSamples < 1 {
		return nil, fmt.Errorf("workers, max_ips и throttle_samples должны быть больше нуля")
	}
	if cfg.ProbeTimeout <= 0 || cfg.RunTimeout <= 0 || cfg.Interval < 0 || cfg.Cooldown < 0 || cfg.ThrottleInterval < 0 {
		return nil, fmt.Errorf("таймауты и интервалы заданы некорректно")
	}
	if cfg.IPsFile == "" || cfg.CheckerBin == "" || cfg.ReportDir == "" || cfg.Ports == "" {
		return nil, fmt.Errorf("files.ips_file, files.checker_bin, files.report_dir и checker.ports не должны быть пустыми")
	}
	return cfg, nil
}

func (c *Config) IsAdmin(id int64) bool {
	for _, a := range c.Admins {
		if a == id {
			return true
		}
	}
	return false
}
