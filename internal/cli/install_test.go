package cli

import (
	"bytes"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	assets "github.com/alaya-agi/alaya"
)

func TestInstallCodexMergesConfiguration(t *testing.T) {
	sandbox := t.TempDir()
	agentHome := filepath.Join(sandbox, "agent home")
	codexHome := filepath.Join(agentHome, ".codex")
	alayaHome := filepath.Join(sandbox, "alaya data")
	command := filepath.Join(sandbox, "alaya.exe")

	if err := os.MkdirAll(codexHome, 0o700); err != nil {
		t.Fatal(err)
	}
	dryRun := runCLI(t, sandbox, nil, nil,
		"--home", alayaHome,
		"--command", command,
		"--agent-home", agentHome,
		"install", "codex", "--dry-run",
	)
	if dryRun.err != nil {
		t.Fatalf("install codex --dry-run: %v\nstderr: %s", dryRun.err, dryRun.stderr)
	}
	for _, path := range []string{
		filepath.Join(codexHome, "config.toml"),
		filepath.Join(codexHome, "hooks.json"),
		filepath.Join(codexHome, "AGENTS.md"),
	} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("dry run created %s", path)
		}
	}

	if err := os.WriteFile(filepath.Join(codexHome, "config.toml"), []byte("[user]\nkey = \"keep\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(codexHome, "hooks.json"), []byte(`{"custom":"keep","hooks":{"SessionStart":[{"hooks":[{"type":"command","command":"user-hook"}]}]}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(codexHome, "AGENTS.md"), []byte("User instructions\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	res := runCLI(t, sandbox, nil, nil,
		"--home", alayaHome,
		"--command", command,
		"--agent-home", agentHome,
		"install", "codex",
	)
	if res.err != nil {
		t.Fatalf("install codex: %v\nstderr: %s", res.err, res.stderr)
	}

	config, err := os.ReadFile(filepath.Join(codexHome, "config.toml"))
	if err != nil {
		t.Fatal(err)
	}
	requireContains(t, "codex config", string(config), "[user]")
	requireContains(t, "codex config", string(config), "[mcp_servers.alaya]")
	requireContains(t, "codex config", string(config), `args = ["serve", "--provider", "codex", "--home", `+strconv.Quote(alayaHome)+`]`)

	hooks := decodeJSON[map[string]any](t, "codex hooks", readFile(t, filepath.Join(codexHome, "hooks.json")))
	if hooks["custom"] != "keep" {
		t.Errorf("codex hooks custom value = %v, want keep", hooks["custom"])
	}
	hookMap := hooks["hooks"].(map[string]any)
	for _, event := range codexHookEvents {
		groups, ok := hookMap[event].([]any)
		if !ok || len(groups) == 0 {
			t.Fatalf("codex hook event %s missing ALAYA group", event)
		}
	}
	sessionGroups := hookMap["SessionStart"].([]any)
	firstGroup := sessionGroups[0].(map[string]any)
	if firstGroup["hooks"].([]any)[0].(map[string]any)["command"] != "user-hook" {
		t.Error("codex installer removed the existing SessionStart hook")
	}
	lastGroup := sessionGroups[len(sessionGroups)-1].(map[string]any)
	lastCommand := lastGroup["hooks"].([]any)[0].(map[string]any)["command"].(string)
	if !strings.Contains(lastCommand, `hook codex --home "`+shellPath(alayaHome)+`"`) {
		t.Errorf("codex ALAYA hook command = %q", lastCommand)
	}

	agents := readFile(t, filepath.Join(codexHome, "AGENTS.md"))
	requireContains(t, "codex AGENTS.md", agents, "User instructions")
	requireContains(t, "codex AGENTS.md", agents, alayaInstructionBegin)
	requireContains(t, "codex AGENTS.md", agents, "agent ID `codex`")

	assertEmbeddedSkill(t, filepath.Join(codexHome, "skills", "alaya"))

	before := snapshotFiles(t, filepath.Join(codexHome, "config.toml"), filepath.Join(codexHome, "hooks.json"), filepath.Join(codexHome, "AGENTS.md"))
	repeat := runCLI(t, sandbox, nil, nil,
		"--home", alayaHome,
		"--command", command,
		"--agent-home", agentHome,
		"install", "codex",
	)
	if repeat.err != nil {
		t.Fatalf("repeat install codex: %v\nstderr: %s", repeat.err, repeat.stderr)
	}
	after := snapshotFiles(t, filepath.Join(codexHome, "config.toml"), filepath.Join(codexHome, "hooks.json"), filepath.Join(codexHome, "AGENTS.md"))
	if !bytes.Equal(before, after) {
		t.Error("repeat codex install changed existing configuration")
	}
}

func TestInstallClaudeMergesConfiguration(t *testing.T) {
	sandbox := t.TempDir()
	agentHome := filepath.Join(sandbox, "agent home")
	claudeHome := filepath.Join(agentHome, ".claude")
	alayaHome := filepath.Join(sandbox, "alaya data")
	command := filepath.Join(sandbox, "alaya.exe")
	mcpPath := filepath.Join(agentHome, ".claude.json")
	settingsPath := filepath.Join(claudeHome, "settings.json")

	if err := os.MkdirAll(claudeHome, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(mcpPath, []byte(`{"keep":9007199254740993,"mcpServers":{"other":{"type":"stdio","command":"other"}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(settingsPath, []byte(`{"custom":"keep","hooks":{"SessionStart":[{"hooks":[{"type":"command","command":"user-hook"}]}]}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(claudeHome, "CLAUDE.md"), []byte("User instructions\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	res := runCLI(t, sandbox, nil, nil,
		"--home", alayaHome,
		"--command", command,
		"--agent-home", agentHome,
		"install", "claude",
	)
	if res.err != nil {
		t.Fatalf("install claude: %v\nstderr: %s", res.err, res.stderr)
	}

	mcpRaw := readFile(t, mcpPath)
	requireContains(t, "claude MCP", mcpRaw, `"keep": 9007199254740993`)
	mcp := decodeJSON[map[string]any](t, "claude MCP", mcpRaw)
	servers := mcp["mcpServers"].(map[string]any)
	if _, ok := servers["other"]; !ok {
		t.Error("claude installer removed an existing MCP server")
	}
	alayaServer := servers["alaya"].(map[string]any)
	if alayaServer["command"] != command {
		t.Errorf("claude ALAYA command = %v, want %s", alayaServer["command"], command)
	}
	if got := strings.Join(stringSlice(t, alayaServer["args"]), " "); got != "serve --provider claude-code --home "+alayaHome {
		t.Errorf("claude ALAYA args = %q", got)
	}

	settings := decodeJSON[map[string]any](t, "claude settings", readFile(t, settingsPath))
	if settings["custom"] != "keep" {
		t.Errorf("claude settings custom value = %v, want keep", settings["custom"])
	}
	hookMap := settings["hooks"].(map[string]any)
	for _, event := range claudeHookEvents {
		if groups, ok := hookMap[event].([]any); !ok || len(groups) == 0 {
			t.Fatalf("claude hook event %s missing ALAYA group", event)
		}
	}
	sessionGroups := hookMap["SessionStart"].([]any)
	if sessionGroups[0].(map[string]any)["hooks"].([]any)[0].(map[string]any)["command"] != "user-hook" {
		t.Error("claude installer removed the existing SessionStart hook")
	}

	instructions := readFile(t, filepath.Join(claudeHome, "CLAUDE.md"))
	requireContains(t, "claude CLAUDE.md", instructions, "User instructions")
	requireContains(t, "claude CLAUDE.md", instructions, alayaInstructionBegin)
	requireContains(t, "claude CLAUDE.md", instructions, "agent ID `claude-code`")
	assertEmbeddedSkill(t, filepath.Join(claudeHome, "skills", "alaya"))
}

func TestInstallDeduplicatesEquivalentHookCommands(t *testing.T) {
	sandbox := t.TempDir()
	agentHome := filepath.Join(sandbox, "agent-home")
	command := filepath.Join(sandbox, "alaya.exe")
	hooksPath := filepath.Join(agentHome, ".codex", "hooks.json")
	if err := os.MkdirAll(filepath.Dir(hooksPath), 0o700); err != nil {
		t.Fatal(err)
	}

	document := map[string]any{
		"hooks": map[string]any{
			"Stop": []any{
				map[string]any{"hooks": []any{map[string]any{"type": "command", "command": "user-hook"}}},
				map[string]any{"hooks": []any{map[string]any{"type": "command", "command": command + " hook codex"}}},
				map[string]any{"hooks": []any{map[string]any{"type": "command", "command": `"` + command + `" hook codex`}}},
			},
		},
	}
	encoded, err := json.Marshal(document)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(hooksPath, encoded, 0o600); err != nil {
		t.Fatal(err)
	}

	res := runCLI(t, sandbox, nil, nil, "--command", command, "--agent-home", agentHome, "install", "codex", "--force")
	if res.err != nil {
		t.Fatalf("install codex with duplicate hooks: %v\nstderr: %s", res.err, res.stderr)
	}

	hooks := decodeJSON[map[string]any](t, "codex hooks", readFile(t, hooksPath))
	stopGroups := hooks["hooks"].(map[string]any)["Stop"].([]any)
	if len(stopGroups) != 2 {
		t.Fatalf("Stop hook group count = %d, want 2 (user + one ALAYA)", len(stopGroups))
	}
	if stopGroups[0].(map[string]any)["hooks"].([]any)[0].(map[string]any)["command"] != "user-hook" {
		t.Error("deduplication removed the user hook")
	}
	alayaCommand := stopGroups[1].(map[string]any)["hooks"].([]any)[0].(map[string]any)["command"].(string)
	wantCommand := shellCommand(command, "hook", "codex")
	if alayaCommand != wantCommand {
		t.Errorf("canonical ALAYA hook command = %q, want %q", alayaCommand, wantCommand)
	}

	repeat := runCLI(t, sandbox, nil, nil, "--command", command, "--agent-home", agentHome, "install", "codex", "--force")
	if repeat.err != nil {
		t.Fatalf("repeat install codex: %v\nstderr: %s", repeat.err, repeat.stderr)
	}
	repeatedHooks := decodeJSON[map[string]any](t, "codex hooks", readFile(t, hooksPath))
	repeatedGroups := repeatedHooks["hooks"].(map[string]any)["Stop"].([]any)
	if len(repeatedGroups) != 2 {
		t.Fatalf("repeat Stop hook group count = %d, want 2", len(repeatedGroups))
	}
}

func TestInstallDeduplicatesSlashVariantsOfHookCommand(t *testing.T) {
	sandbox := t.TempDir()
	agentHome := filepath.Join(sandbox, "agent-home")
	command := filepath.Join(sandbox, "alaya.exe")
	settingsPath := filepath.Join(agentHome, ".claude", "settings.json")
	if err := os.MkdirAll(filepath.Dir(settingsPath), 0o700); err != nil {
		t.Fatal(err)
	}
	backslashCommand := strings.ReplaceAll(command, "/", `\`) + " hook claude"
	forwardCommand := strings.ReplaceAll(command, `\`, "/") + " hook claude"
	document := map[string]any{
		"hooks": map[string]any{
			"Stop": []any{
				map[string]any{"hooks": []any{map[string]any{"type": "command", "command": backslashCommand}}},
				map[string]any{"hooks": []any{map[string]any{"type": "command", "command": "user-hook"}}},
				map[string]any{"hooks": []any{map[string]any{"type": "command", "command": forwardCommand}}},
			},
		},
	}
	encoded, err := json.Marshal(document)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(settingsPath, encoded, 0o600); err != nil {
		t.Fatal(err)
	}

	res := runCLI(t, sandbox, nil, nil, "--command", command, "--agent-home", agentHome, "install", "claude")
	if res.err != nil {
		t.Fatalf("install claude with slash variants: %v\nstderr: %s", res.err, res.stderr)
	}

	settings := decodeJSON[map[string]any](t, "claude settings", readFile(t, settingsPath))
	stopGroups := settings["hooks"].(map[string]any)["Stop"].([]any)
	if len(stopGroups) != 2 {
		t.Fatalf("Stop hook group count = %d, want 2 (user + one ALAYA)", len(stopGroups))
	}
	first := stopGroups[0].(map[string]any)["hooks"].([]any)[0].(map[string]any)["command"]
	second := stopGroups[1].(map[string]any)["hooks"].([]any)[0].(map[string]any)["command"]
	wantCommand := shellCommand(command, "hook", "claude")
	if first == "user-hook" {
		t.Fatalf("deduplication changed the order of user and ALAYA hooks: %v, %v", first, second)
	}
	if first != wantCommand {
		t.Errorf("canonical ALAYA hook command = %q, want %q", first, wantCommand)
	}
	if second != "user-hook" {
		t.Errorf("user hook = %q, want user-hook", second)
	}
}

func TestInstallSkillForce(t *testing.T) {
	sandbox := t.TempDir()
	agentHome := filepath.Join(sandbox, "agent-home")
	skillPath := filepath.Join(agentHome, ".codex", "skills", "alaya", "SKILL.md")
	if err := os.MkdirAll(filepath.Dir(skillPath), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(skillPath, []byte("custom skill"), 0o600); err != nil {
		t.Fatal(err)
	}

	res := runCLI(t, sandbox, nil, nil, "--command", filepath.Join(sandbox, "alaya.exe"), "--agent-home", agentHome, "install", "codex")
	if res.err == nil || !strings.Contains(res.err.Error(), "pass --force") {
		t.Fatalf("modified Skill error = %v, want force hint", res.err)
	}
	if readFile(t, skillPath) != "custom skill" {
		t.Error("failed install modified the Skill")
	}

	forced := runCLI(t, sandbox, nil, nil, "--command", filepath.Join(sandbox, "alaya.exe"), "--agent-home", agentHome, "install", "codex", "--force")
	if forced.err != nil {
		t.Fatalf("install codex --force: %v\nstderr: %s", forced.err, forced.stderr)
	}
	assertEmbeddedSkill(t, filepath.Join(agentHome, ".codex", "skills", "alaya"))
}

func TestInstallCodexUsesAGENTSOverride(t *testing.T) {
	sandbox := t.TempDir()
	agentHome := filepath.Join(sandbox, "agent-home")
	codexHome := filepath.Join(agentHome, ".codex")
	overridePath := filepath.Join(codexHome, "AGENTS.override.md")
	if err := os.MkdirAll(codexHome, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(overridePath, []byte("Override instructions\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	res := runCLI(t, sandbox, nil, nil, "--command", filepath.Join(sandbox, "alaya.exe"), "--agent-home", agentHome, "install", "codex")
	if res.err != nil {
		t.Fatalf("install codex with override: %v\nstderr: %s", res.err, res.stderr)
	}
	instructions := readFile(t, overridePath)
	requireContains(t, "codex AGENTS.override.md", instructions, "Override instructions")
	requireContains(t, "codex AGENTS.override.md", instructions, alayaInstructionBegin)
	if _, err := os.Stat(filepath.Join(codexHome, "AGENTS.md")); !os.IsNotExist(err) {
		t.Fatalf("installer wrote AGENTS.md while AGENTS.override.md exists")
	}
}

func TestInstallHandlesNullJSONMaps(t *testing.T) {
	sandbox := t.TempDir()
	agentHome := filepath.Join(sandbox, "agent-home")
	command := filepath.Join(sandbox, "alaya.exe")

	codexHooksPath := filepath.Join(agentHome, ".codex", "hooks.json")
	if err := os.MkdirAll(filepath.Dir(codexHooksPath), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(codexHooksPath, []byte("null"), 0o600); err != nil {
		t.Fatal(err)
	}
	codexResult := runCLI(t, sandbox, nil, nil, "--command", command, "--agent-home", agentHome, "install", "codex")
	if codexResult.err != nil {
		t.Fatalf("install codex with null hooks: %v\nstderr: %s", codexResult.err, codexResult.stderr)
	}
	codexHooks := decodeJSON[map[string]any](t, "codex hooks", readFile(t, codexHooksPath))
	if codexHooks["description"] != "ALAYA lifecycle capture" {
		t.Errorf("codex hooks description = %#v", codexHooks["description"])
	}

	claudeMCPPath := filepath.Join(agentHome, ".claude.json")
	claudeSettingsPath := filepath.Join(agentHome, ".claude", "settings.json")
	if err := os.MkdirAll(filepath.Dir(claudeSettingsPath), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(claudeMCPPath, []byte("null"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(claudeSettingsPath, []byte(`{"hooks":null}`), 0o600); err != nil {
		t.Fatal(err)
	}
	claudeResult := runCLI(t, sandbox, nil, nil, "--command", command, "--agent-home", agentHome, "install", "claude")
	if claudeResult.err != nil {
		t.Fatalf("install claude with null maps: %v\nstderr: %s", claudeResult.err, claudeResult.stderr)
	}
	claudeMCP := decodeJSON[map[string]any](t, "claude MCP", readFile(t, claudeMCPPath))
	if _, ok := claudeMCP["mcpServers"].(map[string]any); !ok {
		t.Fatalf("claude mcpServers = %#v", claudeMCP["mcpServers"])
	}
	claudeSettings := decodeJSON[map[string]any](t, "claude settings", readFile(t, claudeSettingsPath))
	if _, ok := claudeSettings["hooks"].(map[string]any); !ok {
		t.Fatalf("claude hooks = %#v", claudeSettings["hooks"])
	}
}

func TestInstallHelp(t *testing.T) {
	res := runCLI(t, t.TempDir(), nil, nil, "install", "--help")
	if res.err != nil {
		t.Fatalf("install --help: %v", res.err)
	}
	requireContains(t, "install help", res.stdout, "alaya install <codex|claude>")
	requireContains(t, "install help", res.stdout, "--dry-run")
	requireContains(t, "install help", res.stdout, "--force")
}

func TestAgentInstructionsRequireDepositionValueGate(t *testing.T) {
	instructions := agentInstructions("codex")
	requireContains(t, "agent instructions", instructions, "first apply a value gate")
	requireContains(t, "agent instructions", instructions, "Do not submit an Experience merely because work finished")
	requireContains(t, "agent instructions", instructions, "Skip project-specific implementation details")
	requireContains(t, "agent instructions", instructions, "stable generalizable claims")
}

func assertEmbeddedSkill(t *testing.T, target string) {
	t.Helper()
	for _, name := range []string{"SKILL.md", "SOUL.md"} {
		embedded, err := os.ReadFile(filepath.Join(target, name))
		if err != nil {
			t.Fatalf("read installed skill %s: %v", name, err)
		}
		expected, err := fs.ReadFile(assets.FS, "skills/alaya/"+name)
		if err != nil {
			t.Fatalf("read repository skill %s: %v", name, err)
		}
		if !bytes.Equal(embedded, expected) {
			t.Errorf("installed %s differs from repository Skill", name)
		}
	}
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func snapshotFiles(t *testing.T, paths ...string) []byte {
	t.Helper()
	var snapshot []byte
	for _, path := range paths {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		snapshot = append(snapshot, []byte(path)...)
		snapshot = append(snapshot, 0)
		snapshot = append(snapshot, data...)
		snapshot = append(snapshot, 0)
	}
	return snapshot
}

func stringSlice(t *testing.T, value any) []string {
	t.Helper()
	values, ok := value.([]any)
	if !ok {
		t.Fatalf("value is not a JSON array: %#v", value)
	}
	out := make([]string, 0, len(values))
	for _, item := range values {
		text, ok := item.(string)
		if !ok {
			t.Fatalf("array item is not a string: %#v", item)
		}
		out = append(out, text)
	}
	return out
}
