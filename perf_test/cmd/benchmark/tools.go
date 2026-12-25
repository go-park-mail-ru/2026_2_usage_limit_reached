package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

const vegetaModule = "github.com/tsenart/vegeta/v12"
const vegetaVersion = "v12.12.0"

func (r *runner) pinnedVegeta(ctx context.Context, path string) bool {
	info, err := r.output(ctx, "go", "version", "-m", path)
	if err != nil {
		return false
	}

	for _, line := range strings.Split(info, "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 3 && fields[0] == "mod" && fields[1] == vegetaModule && fields[2] == vegetaVersion {
			return true
		}
	}

	return false
}

func (r *runner) resolveVegeta(ctx context.Context, name string, install bool) (string, error) {
	if name != "vegeta" {
		path, err := exec.LookPath(name)
		if err != nil {
			return "", fmt.Errorf("VEGETA=%s: %w", name, err)
		}
		return filepath.Abs(path)
	}

	local := r.path("bin", "vegeta")
	if _, err := exec.LookPath(local); err == nil && r.pinnedVegeta(ctx, local) {
		return local, nil
	}

	if path, err := exec.LookPath("vegeta"); err == nil && r.pinnedVegeta(ctx, path) {
		return filepath.Abs(path)
	}

	if !install {
		return "", fmt.Errorf("required Vegeta %s not found; run make -C perf_test tools (benchmark installs it automatically)", vegetaVersion)
	}

	if err := os.MkdirAll(filepath.Dir(local), 0700); err != nil {
		return "", err
	}

	fmt.Println("Installing Vegeta", vegetaVersion)
	env := append(os.Environ(), "GOBIN="+filepath.Dir(local))
	if err := r.exec(ctx, env, nil, os.Stdout, "go", "install", vegetaModule+"@"+vegetaVersion); err != nil {
		return "", fmt.Errorf("install Vegeta: %w", err)
	}

	if !r.pinnedVegeta(ctx, local) {
		return "", fmt.Errorf("installed Vegeta version does not match %s", vegetaVersion)
	}

	return local, nil
}
