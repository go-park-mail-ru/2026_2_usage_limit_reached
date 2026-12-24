package main

import (
	"flag"
	"fmt"
	"path/filepath"
	"time"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/perf_test/internal/loadtest"
	"github.com/spf13/viper"
)

const defaultConfigPath = "perf_test/config.yaml"

type experimentConfig struct {
	Data dataConfig `mapstructure:"data"`
	Load loadConfig `mapstructure:"load"`
}

type dataConfig struct {
	Authors int `mapstructure:"authors"`
	Posts   int `mapstructure:"posts"`
	Seed    int `mapstructure:"seed"`
}

type loadConfig struct {
	Mode         string        `mapstructure:"mode"`
	Rate         int           `mapstructure:"rate"`
	ReadDuration time.Duration `mapstructure:"read_duration"`
	MaxWorkers   int           `mapstructure:"max_workers"`
	Settle       time.Duration `mapstructure:"settle"`
	Dynamic      dynamicConfig `mapstructure:"dynamic"`
}

type dynamicConfig struct {
	Write []writeStepConfig `mapstructure:"write"`
	Read  []readStepConfig  `mapstructure:"read"`
}

type writeStepConfig struct {
	RPS   int `mapstructure:"rps"`
	Posts int `mapstructure:"posts"`
}

type readStepConfig struct {
	RPS      int           `mapstructure:"rps"`
	Duration time.Duration `mapstructure:"duration"`
}

func loadExperimentConfig(path string) (experimentConfig, error) {
	var cfg experimentConfig

	v := viper.New()
	v.SetConfigFile(path)
	v.SetConfigType("yaml")

	if err := v.ReadInConfig(); err != nil {
		return cfg, fmt.Errorf("read experiment config: %w", err)
	}

	if err := v.UnmarshalExact(&cfg); err != nil {
		return cfg, fmt.Errorf("parse experiment config: %w", err)
	}

	return cfg, nil
}

func wholeSeconds(name string, d time.Duration) (int, error) {
	if d < time.Second || d%time.Second != 0 {
		return 0, fmt.Errorf("%s must be a positive whole number of seconds", name)
	}

	return int(d / time.Second), nil
}

func (cfg dynamicConfig) writeProfile() (string, error) {
	steps := make([]loadtest.Step, 0, len(cfg.Write))
	for _, step := range cfg.Write {
		if step.RPS < 1 || step.Posts < 1 {
			return "", fmt.Errorf("dynamic.write requires positive rps and posts")
		}

		steps = append(steps, loadtest.Step{
			Rate:   step.RPS,
			Amount: step.Posts,
		})
	}

	return profileString(steps), nil
}

func (cfg dynamicConfig) readProfile() (string, error) {
	steps := make([]loadtest.Step, 0, len(cfg.Read))
	for _, step := range cfg.Read {
		seconds, err := wholeSeconds("dynamic.read.duration", step.Duration)
		if err != nil {
			return "", err
		}

		if step.RPS < 1 {
			return "", fmt.Errorf("dynamic.read requires positive rps")
		}

		steps = append(steps, loadtest.Step{
			Rate:   step.RPS,
			Amount: seconds,
		})
	}

	return profileString(steps), nil
}

func (o *options) applyConfig(f *flag.FlagSet) error {
	path := o.ConfigPath
	if !filepath.IsAbs(path) {
		root, err := findRoot()
		if err != nil {
			return err
		}

		path = filepath.Join(root, path)
	}

	cfg, err := loadExperimentConfig(path)
	if err != nil {
		return err
	}

	changed := make(map[string]bool)
	f.Visit(func(f *flag.Flag) {
		changed[f.Name] = true
	})

	if !changed["authors"] {
		o.Authors = cfg.Data.Authors
	}
	if !changed["posts"] {
		o.Posts = cfg.Data.Posts
	}
	if !changed["seed"] {
		o.Seed = cfg.Data.Seed
	}

	if !changed["mode"] {
		o.Mode = cfg.Load.Mode
	}
	if !changed["rate"] {
		o.Rate = cfg.Load.Rate
	}
	if !changed["max-workers"] {
		o.MaxWorkers = cfg.Load.MaxWorkers
	}

	if !changed["seconds"] {
		o.Seconds, err = wholeSeconds("load.read_duration", cfg.Load.ReadDuration)
		if err != nil {
			return err
		}
	}

	if !changed["settle"] {
		o.Settle, err = wholeSeconds("load.settle", cfg.Load.Settle)
		if err != nil {
			return err
		}
	}

	if !changed["write-profile"] {
		o.WriteProfile, err = cfg.Load.Dynamic.writeProfile()
		if err != nil {
			return err
		}
	}

	if !changed["read-profile"] {
		o.ReadProfile, err = cfg.Load.Dynamic.readProfile()
		if err != nil {
			return err
		}
	}

	return o.validate()
}

func needsConfig(action string) bool {
	switch action {
	case "benchmark", "doctor", "write", "read", "generate":
		return true
	default:
		return false
	}
}
