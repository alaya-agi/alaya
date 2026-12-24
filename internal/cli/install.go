package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"unicode"

	assets "github.com/alaya-agi/alaya"
	"github.com/spf13/cobra"
)

const (
	alayaInstructionBegin = "<!-- alaya:begin -->"
	alayaInstructionEnd   = "<!-- alaya:end -->"

	codexProvider      = "codex"
	claudeCodeProvider = "claude-code"
)

var claudeHookEvents = []string{
	"SessionStart",
	"SessionEnd",
	"UserPromptSubmit",
	"PreToolUse",
	"PostToolUse",
	"PostToolUseFailure",
	"Stop",
	"SubagentStart",
	"SubagentStop",
	"PreCompact",
	"PostCompact",
}

var codexHookEvents = []string{
	"SessionStart",
	"SessionEnd",
	"UserPromptSubmit",
	"PreToolUse",
	"PostToolUse",
	"Stop",
	"SubagentStart",
	"SubagentStop",
	"PreCompact",
	"PostCompact",
	"Interrupt",
}

type installOptions struct {
	agentHome string
	command   string
	dryRun    bool
	force     bool
}

type claudeMCPServer struct {
	Type    string            `json:"type"`
	Command string            `json:"command"`
	Args    []string          `json:"args"`
	Env     map[string]string `json:"env,omitempty"`
}

func newInstallCmd(e *env) *cobra.Command {
	var opts installOptions
	cmd := &cobra.Command{
		Use:   "install <codex|claude>",
		Short: "Install ALAYA into an Agent environment",
		Long: "Install ALAYA into Codex or Claude Code globally.\n\n" +
			"The installer registers the MCP server, merges lifecycle hooks, copies the\n" +
			"portable Skill and adds a managed global instruction block. Existing user\n" +
			"configuration is preserved. The Skill is only overwritten when --force is\n" +
			"set; MCP and hook entries are merged rather than replaced.\n\n" +
			"Use --dry-run to inspect the planned writes. Use --agent-home to select the\n" +
			"parent directory containing .codex / .claude (the default is the user home).\n" +
			"Use --command when the ALAYA executable should be launched by a different\n" +
			"path than the currently running one. A non-default ALAYA data directory can\n" +
			"be selected with the root command's --home flag.",
		Args: cobra.MatchAll(cobra.ExactArgs(1), func(cmd *cobra.Command, args []string) error {
			switch args[0] {
			case "codex", "claude":
				return nil
			default:
				return fmt.Errorf("unsupported agent %q (use codex or claude)", args[0])
			}
		}),
		RunE: func(cmd *cobra.Command, args []string) error {
			return e.runInstall(args[0], opts)
		},
	}
	cmd.Flags().StringVar(&opts.agentHome, "agent-home", "", "parent directory containing .codex / .claude (default: user home)")
	cmd.Flags().StringVar(&opts.command, "command", "", "ALAYA executable path (default: current executable)")
	cmd.Flags().BoolVar(&opts.dryRun, "dry-run", false, "show planned changes without writing files")
	cmd.Flags().BoolVar(&opts.force, "force", false, "overwrite a modified installed Skill and MCP entry")
	return cmd
}

func (e *env) runInstall(agent string, opts installOptions) error {
	userHome, err := e.userHomeDir()
	if err != nil {
		return fmt.Errorf("resolve user home: %w", err)
	}
	agentHome := strings.TrimSpace(opts.agentHome)
	if agentHome == "" {
		agentHome = userHome
	}
	if agentHome, err = filepath.Abs(agentHome); err != nil {
		return fmt.Errorf("resolve agent home: %w", err)
	}

	command := strings.TrimSpace(opts.command)
	if command == "" {
		executable, err := os.Executable()
		if err != nil {
			return fmt.Errorf("resolve ALAYA executable: %w (pass --command <path> to override)", err)
		}
		command = executable
	}
	if command, err = filepath.Abs(command); err != nil {
		return fmt.Errorf("resolve ALAYA command: %w", err)
	}

	alayaHome := ""
	if strings.TrimSpace(e.home) != "" {
		alayaHome, err = filepath.Abs(e.home)
		if err != nil {
			return fmt.Errorf("resolve ALAYA home: %w", err)
		}
	}

	switch agent {
	case "codex":
		return e.installCodex(agentHome, command, alayaHome, opts)
	case "claude":
		return e.installClaude(agentHome, command, alayaHome, opts)
	default:
		return fmt.Errorf("unsupported agent %q", agent)
	}
}

func (e *env) installCodex(agentHome, command, alayaHome string, opts installOptions) error {
	codexHome := filepath.Join(agentHome, ".codex")
	if strings.TrimSpace(opts.agentHome) == "" {
		if envHome := strings.TrimSpace(e.lookupEnv("CODEX_HOME")); envHome != "" {
			codexHome = envHome
		}
	}
	absoluteCodexHome, err := filepath.Abs(codexHome)
	if err != nil {
		return fmt.Errorf("resolve Codex home: %w", err)
	}
	codexHome = absoluteCodexHome

	hookArgs := []string{"hook", "codex"}
	if alayaHome != "" {
		hookArgs = append(hookArgs, "--home", alayaHome)
	}
	serveArgs := []string{"serve", "--provider", codexProvider}
	if alayaHome != "" {
		serveArgs = append(serveArgs, "--home", alayaHome)
	}
	instructions := agentInstructions("codex")

	skillPath := filepath.Join(codexHome, "skills", "alaya")
	if err := prepareSkill(skillPath, opts); err != nil {
		return err
	}
	instructionPath, err := codexInstructionPath(codexHome)
	if err != nil {
		return err
	}
	if err := prepareManagedInstructions(instructionPath, instructions, opts); err != nil {
		return err
	}
	configPath := filepath.Join(codexHome, "config.toml")
	if err := upsertCodexMCP(configPath, command, serveArgs, opts); err != nil {
		return err
	}
	hooksPath := filepath.Join(codexHome, "hooks.json")
	if err := mergeHookConfig(hooksPath, codexHookEvents, command, hookArgs, "ALAYA lifecycle capture", opts); err != nil {
		return err
	}

	e.reportInstall("codex", opts.dryRun, map[string]string{
		"MCP":       configPath,
		"hooks":     hooksPath,
		"Skill":     skillPath,
		"AGENTS.md": instructionPath,
	})
	fmt.Fprintln(e.out(), "  next: review and trust non-managed hooks in Codex with /hooks")
	return nil
}

func (e *env) installClaude(agentHome, command, alayaHome string, opts installOptions) error {
	claudeHome := filepath.Join(agentHome, ".claude")
	hookArgs := []string{"hook", "claude"}
	if alayaHome != "" {
		hookArgs = append(hookArgs, "--home", alayaHome)
	}
	serveArgs := []string{"serve", "--provider", claudeCodeProvider}
	if alayaHome != "" {
		serveArgs = append(serveArgs, "--home", alayaHome)
	}
	instructions := agentInstructions("claude-code")

	skillPath := filepath.Join(claudeHome, "skills", "alaya")
	if err := prepareSkill(skillPath, opts); err != nil {
		return err
	}
	instructionPath := filepath.Join(claudeHome, "CLAUDE.md")
	if err := prepareManagedInstructions(instructionPath, instructions, opts); err != nil {
		return err
	}
	mcpPath := filepath.Join(agentHome, ".claude.json")
	if err := upsertClaudeMCP(mcpPath, command, serveArgs, opts); err != nil {
		return err
	}
	hooksPath := filepath.Join(claudeHome, "settings.json")
	if err := mergeHookConfig(hooksPath, claudeHookEvents, command, hookArgs, "", opts); err != nil {
		return err
	}

	e.reportInstall("claude", opts.dryRun, map[string]string{
		"MCP":       mcpPath,
		"hooks":     hooksPath,
		"Skill":     skillPath,
		"CLAUDE.md": instructionPath,
	})
	return nil
}

func (e *env) reportInstall(agent string, dryRun bool, paths map[string]string) error {
	verb := "installed"
	if dryRun {
		verb = "planned"
	}
	if _, err := fmt.Fprintf(e.out(), "ALAYA %s for %s\n", verb, agent); err != nil {
		return err
	}
	for _, name := range []string{"MCP", "hooks", "Skill", "AGENTS.md", "CLAUDE.md"} {
		path, ok := paths[name]
		if !ok {
			continue
		}
		if _, err := fmt.Fprintf(e.out(), "  %-9s %s\n", name+":", path); err != nil {
			return err
		}
	}
	return nil
}

func codexInstructionPath(codexHome string) (string, error) {
	overridePath := filepath.Join(codexHome, "AGENTS.override.md")
	_, err := os.Stat(overridePath)
	if err == nil {
		return overridePath, nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return "", fmt.Errorf("inspect %s: %w", overridePath, err)
	}
	return filepath.Join(codexHome, "AGENTS.md"), nil
}

func agentInstructions(agentID string) string {
	return fmt.Sprintf(`## ALAYA cognitive loop

- When ALAYA MCP tools are available, use the `+"`alaya`"+` Skill before substantial tasks.
- For a new task, call `+"`alaya_get_context`"+` with a clear task description and save the returned Task ID.
- At meaningful task completion, first apply a value gate: submit an Experience only when a future task would plausibly benefit from its situation, decision, failure, or non-obvious outcome. Do not submit an Experience merely because work finished.
- For an Experience worth keeping, call `+"`alaya_submit_event`"+` with event type `+"`task.completed`"+` and agent ID `+"`%s`"+`, then submit a concise reusable Experience using the returned Event ID. Omit routine action logs, commit hashes, transient workspace state, and one-off project minutiae.
- Propose Memory only for reusable cross-task operational facts, and Knowledge only for stable generalizable claims supported by accepted Memory IDs. Skip project-specific implementation details, status reports, commit/push operations, meta-validation, and tasks with no durable lesson. Never fabricate IDs or claim causal effects.
- Hooks already capture routine lifecycle activity. Continue the task normally if ALAYA tools are unavailable, and never submit secrets or unnecessary sensitive data.
`, agentID)
}

func prepareSkill(target string, opts installOptions) error {
	existing, err := readIfExists(target, "SKILL.md")
	if err != nil {
		return err
	}
	embedded, err := fs.ReadFile(assets.FS, "skills/alaya/SKILL.md")
	if err != nil {
		return fmt.Errorf("read embedded Skill: %w", err)
	}
	if len(existing) > 0 && !bytes.Equal(existing, embedded) && !opts.force {
		return fmt.Errorf("installed Skill differs from the ALAYA Skill at %s; pass --force to replace it", filepath.Join(target, "SKILL.md"))
	}
	existingSoul, err := readIfExists(target, "SOUL.md")
	if err != nil {
		return err
	}
	embeddedSoul, err := fs.ReadFile(assets.FS, "skills/alaya/SOUL.md")
	if err != nil {
		return fmt.Errorf("read embedded Skill persona: %w", err)
	}
	if bytes.Equal(existing, embedded) && bytes.Equal(existingSoul, embeddedSoul) && !opts.force {
		return nil
	}
	if opts.dryRun {
		return nil
	}
	return copySkill(assets.FS, "skills/alaya", target)
}

func readIfExists(dir, name string) ([]byte, error) {
	path := filepath.Join(dir, name)
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	return data, nil
}

func copySkill(fsys fs.FS, source, target string) error {
	return fs.WalkDir(fsys, source, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		relative, err := filepath.Rel(source, path)
		if err != nil {
			return err
		}
		destination := filepath.Join(target, filepath.FromSlash(relative))
		if entry.IsDir() {
			if err := os.MkdirAll(destination, 0o700); err != nil {
				return fmt.Errorf("create %s: %w", destination, err)
			}
			return nil
		}
		data, err := fs.ReadFile(fsys, path)
		if err != nil {
			return fmt.Errorf("read %s: %w", path, err)
		}
		if err := os.MkdirAll(filepath.Dir(destination), 0o700); err != nil {
			return fmt.Errorf("create directory for %s: %w", destination, err)
		}
		if err := os.WriteFile(destination, data, 0o600); err != nil {
			return fmt.Errorf("write %s: %w", destination, err)
		}
		return nil
	})
}

func prepareManagedInstructions(path, instructions string, opts installOptions) error {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		if opts.dryRun {
			return nil
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			return fmt.Errorf("create directory %s: %w", filepath.Dir(path), err)
		}
		return os.WriteFile(path, []byte(alayaInstructionBegin+"\n"+instructions+alayaInstructionEnd+"\n"), 0o600)
	}
	if err != nil {
		return fmt.Errorf("read %s: %w", path, err)
	}
	updated, err := replaceManagedBlock(data, instructions)
	if err != nil {
		return fmt.Errorf("update %s: %w", path, err)
	}
	if bytes.Equal(data, updated) || opts.dryRun {
		return nil
	}
	return os.WriteFile(path, updated, 0o600)
}

func replaceManagedBlock(data []byte, instructions string) ([]byte, error) {
	beginCount := bytes.Count(data, []byte(alayaInstructionBegin))
	endCount := bytes.Count(data, []byte(alayaInstructionEnd))
	if beginCount == 0 && endCount == 0 {
		prefix := data
		separator := []byte("\n\n")
		if len(prefix) == 0 {
			separator = nil
		}
		return append(append(append(prefix, separator...), []byte(alayaInstructionBegin+"\n")...), []byte(instructions+alayaInstructionEnd+"\n")...), nil
	}
	if beginCount != 1 || endCount != 1 {
		return nil, fmt.Errorf("expected exactly one ALAYA managed block, found %d begin and %d end markers", beginCount, endCount)
	}
	begin := bytes.Index(data, []byte(alayaInstructionBegin))
	end := bytes.Index(data[begin:], []byte(alayaInstructionEnd))
	if end < 0 {
		return nil, errors.New("ALAYA managed end marker precedes begin marker")
	}
	end += begin
	updated := append([]byte{}, data[:begin]...)
	updated = append(updated, []byte(alayaInstructionBegin+"\n"+instructions+alayaInstructionEnd)...)
	updated = append(updated, data[end+len(alayaInstructionEnd):]...)
	return updated, nil
}

func upsertCodexMCP(path, command string, args []string, opts installOptions) error {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		if opts.dryRun {
			return nil
		}
		return writeNewCodexMCP(path, command, args)
	}
	if err != nil {
		return fmt.Errorf("read %s: %w", path, err)
	}
	for _, line := range strings.Split(string(data), "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "[mcp_servers.alaya]" || trimmed == `[mcp_servers."alaya"]` {
			return nil
		}
	}
	if opts.dryRun {
		return nil
	}
	block, err := codexMCPBlock(command, args)
	if err != nil {
		return err
	}
	updated := data
	if len(updated) == 0 || !bytes.HasSuffix(updated, []byte("\n")) {
		updated = append(updated, '\n')
	}
	updated = append(updated, block...)
	return os.WriteFile(path, updated, 0o600)
}

func writeNewCodexMCP(path, command string, args []string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("create directory %s: %w", filepath.Dir(path), err)
	}
	block, err := codexMCPBlock(command, args)
	if err != nil {
		return err
	}
	return os.WriteFile(path, block, 0o600)
}

func codexMCPBlock(command string, args []string) ([]byte, error) {
	var out strings.Builder
	out.WriteString("[mcp_servers.alaya]\n")
	out.WriteString("command = " + strconv.Quote(command) + "\n")
	out.WriteString("args = [")
	for index, arg := range args {
		if index > 0 {
			out.WriteString(", ")
		}
		out.WriteString(strconv.Quote(arg))
	}
	out.WriteString("]\n")
	return []byte(out.String()), nil
}

func mergeHookConfig(path string, events []string, command string, commandArgs []string, description string, opts installOptions) error {
	var document map[string]any
	data, err := os.ReadFile(path)
	switch {
	case errors.Is(err, os.ErrNotExist):
		document = map[string]any{}
	case err != nil:
		return fmt.Errorf("read %s: %w", path, err)
	default:
		document, err = decodeJSONMap(path, data)
		if err != nil {
			return err
		}
	}
	if document == nil {
		document = map[string]any{}
	}
	if description != "" {
		if _, exists := document["description"]; !exists {
			document["description"] = description
		}
	}
	hookCommand := shellCommand(command, commandArgs...)
	hooksValue, ok := document["hooks"]
	var hooks map[string]any
	if !ok || hooksValue == nil {
		document["hooks"] = map[string]any{}
		hooksValue = document["hooks"]
		hooks = document["hooks"].(map[string]any)
	} else {
		hooks, ok = hooksValue.(map[string]any)
		if !ok {
			return fmt.Errorf("parse %s: \"hooks\" must be an object", path)
		}
	}
	for _, eventName := range events {
		eventGroups, ok := hooks[eventName].([]any)
		if hooks[eventName] != nil && !ok {
			return fmt.Errorf("parse %s: hooks.%s must be an array", path, eventName)
		}
		if !ok {
			eventGroups = []any{}
		}
		normalizedGroups, alreadyConfigured, err := normalizeHookEventGroups(eventGroups, hookCommand)
		if err != nil {
			return fmt.Errorf("parse %s: hooks.%s: %w", path, eventName, err)
		}
		if alreadyConfigured {
			hooks[eventName] = normalizedGroups
			continue
		}
		timeout := 0
		if eventName == "SessionEnd" || eventName == "Interrupt" {
			timeout = 3
		}
		group := map[string]any{
			"hooks": []any{
				map[string]any{
					"type":    "command",
					"command": hookCommand,
					"timeout": timeout,
				},
			},
		}
		if timeout == 0 {
			delete(group["hooks"].([]any)[0].(map[string]any), "timeout")
		}
		hooks[eventName] = append(eventGroups, group)
	}
	if opts.dryRun {
		return nil
	}
	encoded, err := json.MarshalIndent(document, "", "  ")
	if err != nil {
		return fmt.Errorf("encode %s: %w", path, err)
	}
	encoded = append(encoded, '\n')
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("create directory %s: %w", filepath.Dir(path), err)
	}
	return os.WriteFile(path, encoded, 0o600)
}

func upsertClaudeMCP(path, command string, args []string, opts installOptions) error {
	var document map[string]any
	data, err := os.ReadFile(path)
	switch {
	case errors.Is(err, os.ErrNotExist):
		document = map[string]any{}
	case err != nil:
		return fmt.Errorf("read %s: %w", path, err)
	default:
		document, err = decodeJSONMap(path, data)
		if err != nil {
			return err
		}
	}
	if document == nil {
		document = map[string]any{}
	}
	serversValue, ok := document["mcpServers"]
	var servers map[string]any
	if !ok || serversValue == nil {
		serversValue = map[string]any{}
		document["mcpServers"] = serversValue
		servers = serversValue.(map[string]any)
	} else {
		servers, ok = serversValue.(map[string]any)
		if !ok {
			return fmt.Errorf("parse %s: \"mcpServers\" must be an object", path)
		}
	}
	entry := claudeMCPServer{Type: "stdio", Command: command, Args: args, Env: map[string]string{}}
	if existingValue, ok := servers["alaya"]; ok {
		existing, err := decodeClaudeMCPServer(existingValue)
		if err != nil {
			return fmt.Errorf("parse %s: mcpServers.alaya: %w", path, err)
		}
		if equalClaudeMCP(existing, entry) || opts.dryRun {
			return nil
		}
		if !opts.force {
			return fmt.Errorf("Claude MCP server \"alaya\" already exists with a different command; pass --force to replace it")
		}
	}
	if opts.dryRun {
		return nil
	}
	servers["alaya"] = claudeMCPEntryMap(entry)
	encoded, err := json.MarshalIndent(document, "", "  ")
	if err != nil {
		return fmt.Errorf("encode %s: %w", path, err)
	}
	encoded = append(encoded, '\n')
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("create directory %s: %w", filepath.Dir(path), err)
	}
	return os.WriteFile(path, encoded, 0o600)
}

func decodeClaudeMCPServer(value any) (claudeMCPServer, error) {
	encoded, err := json.Marshal(value)
	if err != nil {
		return claudeMCPServer{}, err
	}
	var server claudeMCPServer
	if err := json.Unmarshal(encoded, &server); err != nil {
		return claudeMCPServer{}, err
	}
	return server, nil
}

func decodeJSONMap(path string, data []byte) (map[string]any, error) {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	var document map[string]any
	if err := decoder.Decode(&document); err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		if err == nil {
			err = errors.New("trailing data")
		}
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}
	return document, nil
}

func claudeMCPEntryMap(entry claudeMCPServer) map[string]any {
	return map[string]any{
		"type":    entry.Type,
		"command": entry.Command,
		"args":    entry.Args,
		"env":     entry.Env,
	}
}

func equalClaudeMCP(left, right claudeMCPServer) bool {
	if left.Type != right.Type || left.Command != right.Command || len(left.Args) != len(right.Args) {
		return false
	}
	for index, arg := range left.Args {
		if right.Args[index] != arg {
			return false
		}
	}
	if len(left.Env) != len(right.Env) {
		return false
	}
	for key, value := range left.Env {
		if right.Env[key] != value {
			return false
		}
	}
	return true
}

func shellCommand(executable string, args ...string) string {
	parts := make([]string, 0, len(args)+1)
	parts = append(parts, quoteShellArgIfNeeded(shellPath(executable)))
	for _, arg := range args {
		parts = append(parts, quoteShellArgIfNeeded(shellPath(arg)))
	}
	return strings.Join(parts, " ")
}

// shellPath converts Windows separators to forward slashes so hook commands
// survive shells (such as Git Bash) that treat backslashes as escapes.
func shellPath(value string) string {
	if runtime.GOOS == "windows" {
		return strings.ReplaceAll(value, `\`, `/`)
	}
	return value
}

// normalizeShellToken makes hook command arguments comparable across path
// separator and (on Windows) letter-case differences.
func normalizeShellToken(value string) string {
	normalized := strings.ReplaceAll(value, `\`, `/`)
	if runtime.GOOS == "windows" {
		normalized = strings.ToLower(normalized)
	}
	return normalized
}

func normalizeHookEventGroups(groups []any, command string) ([]any, bool, error) {
	normalizedGroups := make([]any, 0, len(groups))
	alreadyConfigured := false
	for _, groupValue := range groups {
		group, ok := groupValue.(map[string]any)
		if !ok {
			return nil, false, errors.New("hook group must be an object")
		}
		commandsValue, ok := group["hooks"].([]any)
		if !ok || commandsValue == nil {
			return nil, false, errors.New("hook group \"hooks\" must be an array")
		}
		commands := make([]any, 0, len(commandsValue))
		for _, commandValue := range commandsValue {
			entry, ok := commandValue.(map[string]any)
			if !ok {
				return nil, false, errors.New("hook command must be an object")
			}
			existingCommand, ok := entry["command"].(string)
			if !ok {
				return nil, false, errors.New("hook command must be a string")
			}
			if sameShellCommand(existingCommand, command) {
				if alreadyConfigured {
					continue
				}
				alreadyConfigured = true
				canonicalEntry := make(map[string]any, len(entry))
				for key, value := range entry {
					canonicalEntry[key] = value
				}
				canonicalEntry["command"] = command
				commands = append(commands, canonicalEntry)
				continue
			}
			commands = append(commands, commandValue)
		}
		if len(commands) == 0 {
			continue
		}
		group["hooks"] = commands
		normalizedGroups = append(normalizedGroups, group)
	}
	return normalizedGroups, alreadyConfigured, nil
}

func sameShellCommand(left, right string) bool {
	leftTokens := shellCommandTokens(left)
	rightTokens := shellCommandTokens(right)
	if len(leftTokens) != len(rightTokens) {
		return false
	}
	for index, token := range leftTokens {
		if normalizeShellToken(rightTokens[index]) != normalizeShellToken(token) {
			return false
		}
	}
	return true
}

func shellCommandTokens(command string) []string {
	var tokens []string
	var current strings.Builder
	var inSingleQuote, inDoubleQuote bool
	for index, character := range command {
		switch {
		case inSingleQuote:
			if character == '\'' {
				inSingleQuote = false
			} else {
				current.WriteRune(character)
			}
		case inDoubleQuote:
			if character == '\\' && index+1 < len(command) && command[index+1] == '"' {
				current.WriteRune('"')
				continue
			}
			if character == '"' {
				inDoubleQuote = false
			} else {
				current.WriteRune(character)
			}
		case unicode.IsSpace(character):
			if current.Len() > 0 {
				tokens = append(tokens, current.String())
				current.Reset()
			}
		case character == '\'':
			inSingleQuote = true
		case character == '"':
			inDoubleQuote = true
		default:
			current.WriteRune(character)
		}
	}
	if current.Len() > 0 {
		tokens = append(tokens, current.String())
	}
	return tokens
}

func quoteShellArgIfNeeded(value string) string {
	if strings.ContainsAny(value, " \t\"'") {
		return quoteShellArg(value)
	}
	return value
}

func quoteShellArg(value string) string {
	if runtime.GOOS == "windows" {
		return `"` + strings.ReplaceAll(value, `"`, `\"`) + `"`
	}
	return "'" + strings.ReplaceAll(value, "'", "'\"'\"'") + "'"
}
