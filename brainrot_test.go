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
