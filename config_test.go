package main

import (
	"encoding/json"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"regexp"
	"slices"
	"strings"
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
	want := []check{{kind: "readiness", base: base, key: "test"}, {kind: "scrape", base: base, key: "test", target: "https://example.com"}, {kind: "javascript", base: base, key: "test", target: "https://example.org", marker: "ready"}, {kind: "search", base: base, key: "test", target: "new"}, {kind: "playwright", base: "http://browser:3000"}}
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

// exampleEnv reads an env file the way Docker does. With all set, it also
// enables the commented-out settings.
func exampleEnv(t *testing.T, all bool) map[string]string {
	t.Helper()
	env := map[string]string{}
	for line := range strings.Lines(readExample(t, "config.env.example", all, regexp.MustCompile(`(?m)^# ([A-Z_]+=)`))) {
		if line = strings.TrimSuffix(line, "\n"); line == "" || line[0] == '#' {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			t.Fatalf("not an env file line: %q", line)
		}
		env[k] = v
	}
	return env
}

func readExample(t *testing.T, path string, all bool, commented *regexp.Regexp) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if all {
		data = commented.ReplaceAll(data, []byte("$1"))
	}
	return string(data)
}

func TestExamples(t *testing.T) {
	const base, marker = "http://127.0.0.1:3002", "Browser check passed"
	readiness := check{kind: "readiness", base: base}
	enabled := []check{
		readiness,
		{kind: "scrape", base: base, target: "https://example.org/canary", marker: "Static check passed"},
		{kind: "javascript", base: base, target: "https://example.org/render", marker: marker},
		{kind: "search", base: base, target: "Prometheus monitoring"},
		{kind: "playwright", base: "http://playwright-service:3000"},
	}
	for _, tc := range []struct {
		all                   bool
		envListen, yamlListen string
		want                  []check
	}{
		{false, defaultListen, defaultListen, []check{readiness}},
		{true, ":9716", "127.0.0.1:9716", enabled},
	} {
		yaml := readExample(t, "config.yml.example", tc.all, regexp.MustCompile(`(?m)^# ([a-z-]+: \S)`))
		for _, source := range []struct {
			name, listen string
			args         []string
			env          map[string]string
		}{
			{"env", tc.envListen, nil, exampleEnv(t, tc.all)},
			{"yaml", tc.yamlListen, []string{"-config", configFile(t, yaml)}, nil},
		} {
			for k := range source.env {
				if !slices.Contains(slices.Collect(maps.Values(envNames)), k) {
					t.Errorf("unknown variable %s", k)
				}
			}
			c, err := parseConfig(source.args, envLookup(source.env))
			if err != nil {
				t.Fatalf("%s, all %v: %v", source.name, tc.all, err)
			}
			if c.listen != source.listen || c.interval != 5*time.Minute || c.timeout != 30*time.Second {
				t.Errorf("%s, all %v: wrong server settings: %+v", source.name, tc.all, c)
			}
			if got := c.checks(); !reflect.DeepEqual(got, tc.want) {
				t.Errorf("%s, all %v: checks %+v", source.name, tc.all, got)
			}
		}
	}

	page, err := os.ReadFile("examples/render.html")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(page), marker) {
		t.Error("the fixture contains the marker before JavaScript runs")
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

// parseFrom supplies the same settings through one of the three input sources.
func parseFrom(t *testing.T, source string, settings map[string]string) (config, error) {
	t.Helper()
	var args []string
	env := map[string]string{}
	switch source {
	case "flag":
		for k, v := range settings {
			args = append(args, "-"+k+"="+v)
		}
	case "env":
		for k, v := range settings {
			env[envNames[k]] = v
		}
	case "yaml":
		data, err := json.Marshal(settings) // JSON strings are valid YAML.
		if err != nil {
			t.Fatal(err)
		}
		args = []string{"-config", configFile(t, string(data))}
	}
	return parseConfig(args, envLookup(env))
}

func TestSettingValidation(t *testing.T) {
	const secret = "sentinel-secret"
	type settings = map[string]string
	for _, tc := range []struct {
		settings settings
		bad      string // Setting named in the error, empty if valid.
	}{
		{settings{"api": "http://api/prefix/"}, ""},
		{settings{"api": "http://[::1]"}, ""},
		{settings{"api": "http://[::1]:3002/prefix"}, ""},
		{settings{"api": "http://api:1"}, ""},
		{settings{"api": "https://api:65535"}, ""},
		{settings{"api": "https://api:65536/" + secret}, "api"},
		{settings{"api": "https://api:0"}, "api"},
		{settings{"api": "https://api:/" + secret}, "api"},
		{settings{"api": "http://[::1]:"}, "api"},
		{settings{"api": "http://[::1]:65536"}, "api"},
		{settings{"api": "http://[::1/" + secret}, "api"},
		{settings{"api": "http://api:" + secret}, "api"},
		{settings{"api": "http://api/%zz" + secret}, "api"},
		{settings{"api": "http://api/p?tenant=" + secret}, "api"},
		{settings{"api": "http://api/p?"}, "api"},
		{settings{"api": "http://api/p#" + secret}, "api"},
		{settings{"api": "http://api/p#"}, "api"},
		{settings{"api": "http://user:" + secret + "@api"}, "api"},
		{settings{"api": "ftp://" + secret}, "api"},
		{settings{"api": "http:///" + secret}, "api"},
		{settings{"api": "http://:3002"}, "api"},
		{settings{"api": " "}, "api"},
		{settings{"api": ""}, "api"},
		{settings{"playwright": "http://browser:3000/p/"}, ""},
		{settings{"playwright": ""}, ""},
		{settings{"playwright": "http://browser?" + secret}, "playwright"},
		{settings{"playwright": "http://browser#"}, "playwright"},
		{settings{"playwright": "http://browser:65536"}, "playwright"},
		{settings{"scrape-url": "https://example.com/a/?q=1#top"}, ""},
		{settings{"scrape-url": "https://example.com:65536/" + secret}, "scrape-url"},
		{settings{"scrape-url": "https://" + secret + "@example.com"}, "scrape-url"},
		{settings{"scrape-url": "https://example.com", "expect": " two  words "}, ""},
		{settings{"scrape-url": "https://example.com", "expect": ""}, ""},
		{settings{"scrape-url": "https://example.com", "expect": "\t\n"}, "expect"},
		{settings{"expect": secret}, "expect"},
		{settings{"js-url": "https://example.com/?a#b", "js-expect": " ready"}, ""},
		{settings{"js-url": "", "js-expect": ""}, ""},
		{settings{"js-url": "https://example.com", "js-expect": " "}, "js-expect"},
		{settings{"js-url": "https://example.com/" + secret}, "js-expect"},
		{settings{"js-expect": secret}, "js-expect"},
		{settings{"js-url": "https://example.com:0/" + secret, "js-expect": "x"}, "js-url"},
		{settings{"search": " query "}, ""},
		{settings{"search": ""}, ""},
		{settings{"search": " \u00a0"}, "search"},
		{settings{"listen": ":9716"}, ""},
		{settings{"listen": "127.0.0.1:0"}, ""},
		{settings{"listen": ""}, "listen"},
		{settings{"interval": "0s"}, "interval"},
		{settings{"timeout": "-1s"}, "timeout"},
	} {
		for _, source := range []string{"flag", "env", "yaml"} {
			c, err := parseFrom(t, source, tc.settings)
			if tc.bad == "" {
				if err != nil {
					t.Errorf("%s %q: %v", source, tc.settings, err)
				}
				if v, ok := tc.settings["search"]; ok && c.query != v {
					t.Errorf("%s: search changed to %q", source, c.query)
				}
				if v, ok := tc.settings["expect"]; ok && c.marker != v {
					t.Errorf("%s: expect changed to %q", source, c.marker)
				}
				continue
			}
			if err == nil {
				t.Errorf("%s: accepted %q", source, tc.settings)
				continue
			}
			if !strings.HasPrefix(err.Error(), tc.bad+" (") {
				t.Errorf("%s %q: error does not name %s: %v", source, tc.settings, tc.bad, err)
			}
			if strings.Contains(err.Error(), secret) {
				t.Errorf("%s: value leaked: %v", source, err)
			}
		}
	}
}

func TestEmptyOverrides(t *testing.T) {
	path := configFile(t, "search: yaml\nplaywright: http://browser\n")
	c, err := parseConfig([]string{"-config", path, "-search="}, envLookup(map[string]string{"FIRECRAWL_SEARCH": "env", "FIRECRAWL_PLAYWRIGHT": ""}))
	if err != nil {
		t.Fatal(err)
	}
	if c.query != "" || c.pw != "" {
		t.Fatalf("overrides ignored: %q %q", c.query, c.pw)
	}
}

func TestPrefixedRequests(t *testing.T) {
	const page, jsPage = "https://example.com/a%2Fb/?q=1&r=2#top", "https://example.org/?#js"
	requests := map[string]string{}
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct{ URL string }
		if r.Method == "POST" {
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Error(err)
			}
		}
		requests[r.Method+" "+r.RequestURI+" "+body.URL] = r.Header.Get("Authorization")
	}))
	defer s.Close()
	c, err := parseConfig([]string{"-api=" + s.URL + "/a%2Fb/c//", "-playwright=" + s.URL + "/pw/", "-scrape-url=" + page, "-js-url=" + jsPage, "-js-expect=x", "-search=q"}, envLookup(map[string]string{"FIRECRAWL_API_KEY": "test"}))
	if err != nil {
		t.Fatal(err)
	}
	for _, check := range c.checks() {
		probe(t.Context(), check)
	}
	want := map[string]string{
		"GET /a%2Fb/c/v0/health/readiness ": "Bearer test",
		"POST /a%2Fb/c/v2/scrape " + page:   "Bearer test",
		"POST /a%2Fb/c/v2/scrape " + jsPage: "Bearer test",
		"POST /a%2Fb/c/v2/search ":          "Bearer test",
		"GET /pw/health ":                   "",
	}
	if !reflect.DeepEqual(requests, want) {
		t.Errorf("got %q", requests)
	}
}
