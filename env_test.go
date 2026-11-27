package main

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestIsLoopbackListen(t *testing.T) {
	cases := []struct {
		host string
		want bool
	}{
		{"127.0.0.1", true},
		{"127.0.0.2", true},
		{"localhost", true},
		{"LOCALHOST", true},
		{"  localhost  ", true},
		{"::1", true},
		{"[::1]", true},
		{"", false},
		{"0.0.0.0", false},
		{"::", false},
		{"[::]", false},
		{"192.168.1.10", false},
		{"10.0.0.1", false},
		{"example.com", false},
	}
	for _, c := range cases {
		if got := isLoopbackListen(c.host); got != c.want {
			t.Errorf("isLoopbackListen(%q) = %v，期望 %v", c.host, got, c.want)
		}
	}
}

func TestEnvHelpers(t *testing.T) {
	t.Setenv("TEST_ENV_STR", "custom")
	t.Setenv("TEST_ENV_INT", "42")
	t.Setenv("TEST_ENV_BOOL", "true")

	if got := envOr("TEST_ENV_STR", "def"); got != "custom" {
		t.Fatalf("envOr = %q，期望 custom", got)
	}
	if got := envOr("TEST_ENV_MISSING", "def"); got != "def" {
		t.Fatalf("envOr missing = %q，期望 def", got)
	}
	if got := envInt("TEST_ENV_INT", 7); got != 42 {
		t.Fatalf("envInt = %d，期望 42", got)
	}
	if got := envInt("TEST_ENV_MISSING", 7); got != 7 {
		t.Fatalf("envInt missing = %d，期望 7", got)
	}
	if got := envBool("TEST_ENV_BOOL", false); !got {
		t.Fatal("envBool = false，期望 true")
	}
	if got := envBool("TEST_ENV_MISSING", true); !got {
		t.Fatal("envBool missing = false，期望 true")
	}
}

func TestDefaultDataPath(t *testing.T) {
	got := defaultDataPath()
	if !strings.HasSuffix(filepath.ToSlash(got), "deepaicode2api-data.json") {
		t.Fatalf("defaultDataPath() = %q，应以 deepaicode2api-data.json 结尾", got)
	}
}
