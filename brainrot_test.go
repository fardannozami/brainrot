package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseConfig(t *testing.T) {
	p := filepath.Join(t.TempDir(), "config")
	os.WriteFile(p, []byte("delay = 3\nmute = no\nwindow=\"400x700+0+0\"\n# source = x\nsource = ytsearch5:cats\nmpv_opts = --volume=60 --speed=1.2\n"), 0o644)
	f, _ := os.Open(p)
	defer f.Close()
	c := defaultConfig()
	parseConfig(f, &c)
	if c.Delay != 3 || c.Mute || c.Window != "400x700+0+0" || len(c.Sources) != 1 || len(c.MpvOpts) != 2 {
		t.Fatalf("config salah: %+v", c)
	}
}

func TestSessionKey(t *testing.T) {
	t.Setenv("COMMANDCODE_SESSION_ID", "")
	cases := []struct {
		args []string
		in   map[string]any
		want string
	}{
		{nil, nil, "default"},
		{nil, map[string]any{"session_id": "abc-123"}, "abc-123"},
		{[]string{"--session", "opencode-x/../y"}, nil, "opencode-x..y"},
	}
	for _, c := range cases {
		if got := sessionKey(c.args, c.in); got != c.want {
			t.Errorf("sessionKey(%v, %v) = %q, mau %q", c.args, c.in, got, c.want)
		}
	}
}

func TestMergeHooksKeepsOtherHooks(t *testing.T) {
	p := filepath.Join(t.TempDir(), "settings.json")
	orig := `{"model":"x","hooks":{"Stop":[{"hooks":[{"type":"command","command":"notify-send done"}]}]}}`
	os.WriteFile(p, []byte(orig), 0o644)
	ev := map[string]string{"UserPromptSubmit": "start", "Stop": "stop"}

	for i := 0; i < 2; i++ { // dua kali: harus idempotent
		if err := mergeHooks(p, ev, true); err != nil {
			t.Fatal(err)
		}
	}
	var root map[string]any
	b, _ := os.ReadFile(p)
	json.Unmarshal(b, &root)
	hooks := root["hooks"].(map[string]any)
	if root["model"] != "x" || len(hooks["Stop"].([]any)) != 2 || len(hooks["UserPromptSubmit"].([]any)) != 1 {
		t.Fatalf("hasil merge salah: %s", b)
	}
	if !installed(Agent{File: p, Events: ev}) {
		t.Fatal("installed() harus true")
	}

	if err := mergeHooks(p, ev, false); err != nil {
		t.Fatal(err)
	}
	b, _ = os.ReadFile(p)
	if strings.Contains(string(b), "brainrot") || !strings.Contains(string(b), "notify-send") {
		t.Fatalf("uninstall salah: %s", b)
	}
}

func TestMergeHooksRefusesInvalidJSON(t *testing.T) {
	p := filepath.Join(t.TempDir(), "settings.json")
	os.WriteFile(p, []byte("{ // komentar"), 0o644)
	if err := mergeHooks(p, map[string]string{"Stop": "stop"}, true); err == nil {
		t.Fatal("harus menolak JSON tidak valid")
	}
	if b, _ := os.ReadFile(p); string(b) != "{ // komentar" {
		t.Fatal("file tidak boleh diubah")
	}
}

func TestShellQuote(t *testing.T) {
	if got, want := shellQuote(`/tmp/brainrot agent/$(touch /tmp/pwned);'x`), `'/tmp/brainrot agent/$(touch /tmp/pwned);'\''x'`; got != want {
		t.Fatalf("shellQuote() = %q, want %q", got, want)
	}
}

func TestPurgeDataDirRefusesBroadPaths(t *testing.T) {
	for _, path := range []string{"/", t.TempDir(), filepath.Dir(t.TempDir())} {
		if err := purgeDataDir(path); err == nil {
			t.Fatalf("purgeDataDir(%q) harus ditolak", path)
		}
	}
}

func TestPurgeDataDirAllowsBrainrotDir(t *testing.T) {
	parent := t.TempDir()
	path := filepath.Join(parent, "brainrot")
	if err := os.Mkdir(path, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(path, "marker"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := purgeDataDir(path); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("direktori brainrot belum dihapus: %v", err)
	}
}

func TestIPCPathUsesSessionToken(t *testing.T) {
	if a, b := ipcPath("session", "token-a"), ipcPath("session", "token-b"); a == b {
		t.Fatalf("IPC path tidak boleh sama untuk token berbeda: %q", a)
	}
}

func TestStopWaitsForSubagents(t *testing.T) {
	t.Setenv("BRAINROT_CACHE", t.TempDir())
	t.Setenv("BRAINROT_CONFIG", t.TempDir())
	key := "sess"
	writeState(State{Key: key, Token: "t", RunnerPid: os.Getpid()})
	trackSubagent(key, map[string]any{"agent_id": "a1"}, true)

	hookStopEvent(key, map[string]any{"hook_event_name": "Stop"})
	if _, ok := readState(key); !ok {
		t.Fatal("Stop menutup jendela padahal subagent masih jalan")
	}
	trackSubagent(key, map[string]any{"agent_id": "a1"}, false)
	hookStopEvent(key, map[string]any{"hook_event_name": "Stop"})
	if _, ok := readState(key); ok {
		t.Fatal("Stop tidak menutup jendela setelah subagent selesai")
	}

	writeState(State{Key: key, Token: "t", RunnerPid: os.Getpid()})
	trackSubagent(key, map[string]any{"agent_id": "a2"}, true)
	hookStopEvent(key, map[string]any{"hook_event_name": "Notification", "notification_type": "permission_prompt"})
	if _, ok := readState(key); ok {
		t.Fatal("permintaan izin harus selalu menutup jendela")
	}
}
