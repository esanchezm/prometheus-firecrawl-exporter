package main

import (
	"os"
	"reflect"
	"testing"
	"time"
)

func configFile(t *testing.T, data string) string {
	t.Helper()
	path := t.TempDir() + "/config.yml"
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestConfigLayers(t *testing.T) {
	path := configFile(t, `api: http://api:3002/
listen: ':9000'
interval: 1h
scrape-url: https://example.com
expect: Example
js-url: https://example.org
js-expect: ready
search: old
playwright: http://browser:3000/
`)
	env := map[string]string{"EXPORTER_INTERVAL": "2m", "FIRECRAWL_SEARCH": "new", "FIRECRAWL_API_KEY": "test"}
	c, err := parseConfig([]string{"-interval=3m", "-config", path, "-expect="}, envLookup(env))
	if err != nil {
		t.Fatal(err)
	}
	if c.listen != ":9000" || c.interval != 3*time.Minute || c.timeout != 30*time.Second {
		t.Fatal("wrong server settings")
	}
	const base = "http://api:3002"
	want := []check{{kind: "readiness", base: base, key: "test"}, {"scrape", base, "test", "https://example.com", ""}, {"javascript", base, "test", "https://example.org", "ready"}, {"search", base, "test", "new", ""}, {kind: "playwright", base: "http://browser:3000"}}
	if got := c.checks(); !reflect.DeepEqual(got, want) {
		t.Fatalf("checks: %#v", got)
	}
}

func envLookup(env map[string]string) func(string) (string, bool) {
	return func(k string) (string, bool) { v, ok := env[k]; return v, ok }
}
func TestDefaults(t *testing.T) {
	for _, args := range [][]string{nil, {"-config=config.yml.example"}} {
		c, err := parseConfig(args, envLookup(nil))
		if err != nil {
			t.Fatal(err)
		}
		if c.listen != defaultListen || c.interval != 5*time.Minute || c.timeout != 30*time.Second || !reflect.DeepEqual(c.checks(), []check{{kind: "readiness", base: "http://127.0.0.1:3002"}}) {
			t.Fatalf("unexpected defaults: %+v", c)
		}
	}
}

func TestEnvironmentMatchesFlags(t *testing.T) {
	env := map[string]string{"EXPORTER_LISTEN": ":1234", "EXPORTER_TIMEOUT": "5s", "EXPORTER_INTERVAL": "1m", "FIRECRAWL_API": "https://api", "FIRECRAWL_SCRAPE_URL": "https://example.com", "FIRECRAWL_EXPECT": "example", "FIRECRAWL_JS_URL": "https://js", "FIRECRAWL_JS_EXPECT": "ready", "FIRECRAWL_SEARCH": "query", "FIRECRAWL_PLAYWRIGHT": "http://browser"}
	got, err := parseConfig(nil, envLookup(env))
	if err != nil {
		t.Fatal(err)
	}
	want, err := parseConfig([]string{"-listen=:1234", "-timeout=5s", "-interval=1m", "-api=https://api", "-scrape-url=https://example.com", "-expect=example", "-js-url=https://js", "-js-expect=ready", "-search=query", "-playwright=http://browser"}, envLookup(nil))
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}

func TestInvalidConfig(t *testing.T) {
	for _, data := range []string{"", "[", "[]", "api-key: forbidden", "config: recursive", "scrape_url: wrong", "search: one\nsearch: two", "api: null", "search: [a,b]", "{}\n---\n{}", "interval: tomorrow"} {
		if _, err := parseConfig([]string{"-config", configFile(t, data)}, envLookup(nil)); err == nil {
			t.Errorf("accepted YAML %q", data)
		}
	}
	for _, arg := range []string{"-config=", "extra", "-api-key=forbidden", "-interval=0", "-timeout=-1s", "-api=", "-listen=", "-api=ftp://host", "-playwright=http://user@browser", "-expect=missing", "-js-url=https://js", "-js-expect=missing"} {
		if _, err := parseConfig([]string{arg}, envLookup(nil)); err == nil {
			t.Errorf("accepted %q", arg)
		}
	}
	if _, err := parseConfig(nil, envLookup(map[string]string{"EXPORTER_TIMEOUT": "bad"})); err == nil {
		t.Error("accepted bad timeout")
	}
}
