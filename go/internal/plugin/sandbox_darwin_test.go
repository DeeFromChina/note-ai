//go:build darwin

package plugin

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestSandboxProfileBlocksHostData 用真实 sandbox-exec 验证工作区边界：
// 插件进程读不到宿主数据目录，但能读自己的插件包、读写自己的工作区。
func TestSandboxProfileBlocksHostData(t *testing.T) {
	if sandboxMode() == SandboxModeOff {
		t.Skip("sandbox disabled by env")
	}
	if _, err := os.Stat(sandboxExecPath); err != nil {
		t.Skip("sandbox-exec not available")
	}

	dir := t.TempDir()
	dataDir := filepath.Join(dir, "data")
	pluginRoot := filepath.Join(dir, "plugins", "note-ai.demo")
	workspace := filepath.Join(dataDir, "workspaces", "note-ai.demo")
	for _, path := range []string{
		filepath.Join(dataDir, "sessions"),
		filepath.Join(dataDir, "workspaces", "note-ai.other"),
		workspace,
		pluginRoot,
	} {
		if err := os.MkdirAll(path, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	secret := filepath.Join(dataDir, "sessions", "secret.json")
	if err := os.WriteFile(secret, []byte(`{"content":"user data"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	otherWorkspaceFile := filepath.Join(dataDir, "workspaces", "note-ai.other", "state.json")
	if err := os.WriteFile(otherWorkspaceFile, []byte(`{"owner":"other"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	ownFile := filepath.Join(workspace, "settings.json")
	if err := os.WriteFile(ownFile, []byte(`{"ok":true}`), 0o644); err != nil {
		t.Fatal(err)
	}

	spec := sandboxSpec{
		PluginID:     "note-ai.demo",
		RootDir:      pluginRoot,
		WorkspaceDir: workspace,
		DataDir:      dataDir,
	}

	run := func(target string) (string, bool) {
		argv, ok := buildSandboxCommand(spec, "/bin/cat", []string{target})
		if !ok {
			t.Skip("sandbox command unavailable")
		}
		output, err := exec.Command(argv[0], argv[1:]...).CombinedOutput()
		return string(output), err == nil
	}

	if output, ok := run(secret); ok {
		t.Errorf("plugin should not read host sessions, got output: %s", output)
	}
	if output, ok := run(otherWorkspaceFile); ok {
		t.Errorf("plugin should not read other plugin workspace, got output: %s", output)
	}
	output, ok := run(ownFile)
	if !ok {
		t.Fatalf("plugin should read its own workspace file: %s", output)
	}
	if !strings.Contains(output, `"ok":true`) {
		t.Errorf("unexpected workspace content: %s", output)
	}
}

// TestSandboxProfileKeepsWorkspaceWritable 验证插件可以写自己的工作区。
func TestSandboxProfileKeepsWorkspaceWritable(t *testing.T) {
	if sandboxMode() == SandboxModeOff {
		t.Skip("sandbox disabled by env")
	}
	if _, err := os.Stat(sandboxExecPath); err != nil {
		t.Skip("sandbox-exec not available")
	}

	dir := t.TempDir()
	dataDir := filepath.Join(dir, "data")
	workspace := filepath.Join(dataDir, "workspaces", "note-ai.demo")
	if err := os.MkdirAll(workspace, 0o755); err != nil {
		t.Fatal(err)
	}

	spec := sandboxSpec{
		PluginID:     "note-ai.demo",
		RootDir:      filepath.Join(dir, "plugins", "note-ai.demo"),
		WorkspaceDir: workspace,
		DataDir:      dataDir,
	}

	writeCmd := "echo hello > " + filepath.Join(workspace, "out.txt")
	argv, ok := buildSandboxCommand(spec, "/bin/sh", []string{"-c", writeCmd})
	if !ok {
		t.Skip("sandbox command unavailable")
	}
	if output, err := exec.Command(argv[0], argv[1:]...).CombinedOutput(); err != nil {
		t.Fatalf("workspace write should succeed: %s", output)
	}
	raw, err := os.ReadFile(filepath.Join(workspace, "out.txt"))
	if err != nil {
		t.Fatalf("read written file: %v", err)
	}
	if strings.TrimSpace(string(raw)) != "hello" {
		t.Errorf("content = %q", raw)
	}

	// 写宿主数据目录必须被拒绝。
	blocked := "echo hacked > " + filepath.Join(dataDir, "sessions", "evil.json")
	argv, ok = buildSandboxCommand(spec, "/bin/sh", []string{"-c", blocked})
	if !ok {
		t.Skip("sandbox command unavailable")
	}
	if output, err := exec.Command(argv[0], argv[1:]...).CombinedOutput(); err == nil {
		t.Errorf("host data write should be blocked, output: %s", output)
	}
}
