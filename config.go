package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"
)

// The container build changes this default, not the precedence of -listen.
var defaultListen = "127.0.0.1:9716"

type config struct {
	listen, api, key, target, marker, js, jsMarker, query, pw string
	interval, timeout                                         time.Duration
}

var envNames = map[string]string{
	"listen":     "EXPORTER_LISTEN",
	"api":        "FIRECRAWL_API",
	"scrape-url": "FIRECRAWL_SCRAPE_URL",
	"expect":     "FIRECRAWL_EXPECT",
	"js-url":     "FIRECRAWL_JS_URL",
	"js-expect":  "FIRECRAWL_JS_EXPECT",
	"search":     "FIRECRAWL_SEARCH",
	"playwright": "FIRECRAWL_PLAYWRIGHT",
	"interval":   "EXPORTER_INTERVAL",
	"timeout":    "EXPORTER_TIMEOUT",
}

// errVersion reports that -version was given. Nothing else has been read or checked.
var errVersion = errors.New("version requested")

func parseConfig(args []string, lookup func(string) (string, bool)) (config, error) {
	var c config
	var interval, timeout string
	fs := flag.NewFlagSet("exporter", flag.ContinueOnError)
	fs.SetOutput(io.Discard) // Parse errors may quote values.
	showVersion := fs.Bool("version", false, "Print version information and exit")
	path := fs.String("config", "", "Path to a YAML configuration file")
	fs.StringVar(&c.listen, "listen", defaultListen, "HTTP listen address")
	fs.StringVar(&c.api, "api", "http://127.0.0.1:3002", "Firecrawl base URL")
	fs.StringVar(&c.target, "scrape-url", "", "URL to extract without cache")
	fs.StringVar(&c.marker, "expect", "", "Required substring in extracted Markdown")
	fs.StringVar(&c.js, "js-url", "", "URL with a JavaScript-generated marker")
	fs.StringVar(&c.jsMarker, "js-expect", "", "Required rendered substring")
	fs.StringVar(&c.query, "search", "", "Web search query")
	fs.StringVar(&c.pw, "playwright", "", "Playwright service base URL")
	fs.StringVar(&interval, "interval", "5m", "Delay between runs of each probe as a `duration`")
	fs.StringVar(&timeout, "timeout", "30s", "Deadline per request as a `duration`")

	if err := fs.Parse(args); err != nil {
		if err == flag.ErrHelp {
			fs.SetOutput(os.Stderr)
			fs.Usage()
		} else if strings.HasPrefix(err.Error(), "bad flag syntax") {
			err = errors.New("bad flag syntax, expected -name=value")
		} else if strings.HasPrefix(err.Error(), "invalid boolean value") {
			err = errors.New("-version does not take a value")
		}
		return config{}, err
	}
	if *showVersion {
		return config{}, errVersion
	}
	if fs.NArg() != 0 {
		return config{}, errors.New("unexpected positional arguments")
	}
	// Only apply lower-priority values to flags not explicitly supplied.
	explicit := make(map[string]bool)
	fs.Visit(func(f *flag.Flag) { explicit[f.Name] = true })
	var file map[string]string
	if explicit["config"] {
		var err error
		file, err = readConfig(*path)
		if err != nil {
			return config{}, fmt.Errorf("config %q: %w", *path, err)
		}
	}
	for name, env := range envNames {
		if explicit[name] {
			continue
		}
		value, ok := lookup(env)
		if !ok {
			value, ok = file[name]
		}
		if ok {
			if err := fs.Set(name, value); err != nil {
				return config{}, settingError(name, "is invalid")
			}
		}
	}
	// Durations are parsed here because the flag package would quote bad values.
	var err error
	if c.interval, err = time.ParseDuration(interval); err != nil {
		return config{}, settingError("interval", "must be a duration such as 5m")
	}
	if c.timeout, err = time.ParseDuration(timeout); err != nil {
		return config{}, settingError("timeout", "must be a duration such as 30s")
	}
	c.key, _ = lookup("FIRECRAWL_API_KEY")
	if err := c.validate(); err != nil {
		return config{}, err
	}
	c.api = strings.TrimRight(c.api, "/")
	c.pw = strings.TrimRight(c.pw, "/")
	return c, nil
}

func readConfig(path string) (map[string]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	dec := yaml.NewDecoder(f)
	var doc yaml.Node
	if err := dec.Decode(&doc); err != nil {
		if strings.Contains(err.Error(), "unknown anchor") {
			// The message quotes the value. An unquoted leading * makes it an alias.
			return nil, errors.New("unknown YAML alias, quote values that start with *")
		}
		return nil, err
	}
	root := doc.Content[0]
	if root.Kind != yaml.MappingNode {
		return nil, errors.New("expected a YAML mapping")
	}
	values := make(map[string]string)
	for i := 0; i < len(root.Content); i += 2 {
		k, v := root.Content[i], root.Content[i+1]
		if k.Kind != yaml.ScalarNode || envNames[k.Value] == "" {
			return nil, fmt.Errorf("unknown setting %q", k.Value)
		}
		if _, ok := values[k.Value]; ok {
			return nil, fmt.Errorf("duplicate setting %q", k.Value)
		}
		if v.Kind != yaml.ScalarNode || v.ShortTag() == "!!null" {
			return nil, fmt.Errorf("%s requires a scalar value", k.Value)
		}
		values[k.Value] = v.Value
	}
	if err := dec.Decode(&doc); err != io.EOF {
		return nil, errors.New("expected a single YAML document")
	}
	return values, nil
}

// settingError never includes the value, which may hold a token or private URL.
func settingError(name, constraint string) error {
	return fmt.Errorf("%s (%s): %s", name, envNames[name], constraint)
}

func (c config) validate() error {
	if c.interval <= 0 {
		return settingError("interval", "must be positive")
	}
	if c.timeout <= 0 {
		return settingError("timeout", "must be positive")
	}
	if c.listen == "" {
		return settingError("listen", "must not be empty")
	}
	if c.api == "" {
		return settingError("api", "must not be empty")
	}
	for _, s := range []struct{ name, value string }{{"search", c.query}, {"expect", c.marker}, {"js-expect", c.jsMarker}} {
		if s.value != "" && strings.TrimSpace(s.value) == "" {
			return settingError(s.name, "must contain more than whitespace")
		}
	}
	if c.js != "" && c.jsMarker == "" {
		return settingError("js-expect", "is required with js-url")
	}
	if c.js == "" && c.jsMarker != "" {
		return settingError("js-expect", "requires js-url")
	}
	if c.marker != "" && c.target == "" {
		return settingError("expect", "requires scrape-url")
	}
	for _, s := range []struct {
		name, value string
		service     bool
	}{{"api", c.api, true}, {"playwright", c.pw, true}, {"scrape-url", c.target, false}, {"js-url", c.js, false}} {
		if s.value == "" {
			continue
		}
		if problem := urlProblem(s.value); problem != "" {
			return settingError(s.name, problem)
		}
		// Endpoint paths are appended to service bases, so nothing may follow the path.
		if s.service && strings.ContainsAny(s.value, "?#") {
			return settingError(s.name, "must not contain a query string or fragment")
		}
	}
	return nil
}

func urlProblem(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return "must be a valid URL"
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return "must use http or https"
	}
	if u.User != nil {
		return "must not contain credentials"
	}
	if u.Hostname() == "" {
		return "must include a hostname"
	}
	if port := u.Port(); port != "" || strings.HasSuffix(u.Host, ":") {
		if n, err := strconv.ParseUint(port, 10, 16); err != nil || n == 0 {
			return "must use a port between 1 and 65535"
		}
	}
	return ""
}

func (c config) checks() []check {
	base, key := c.api, c.key
	checks := []check{{kind: kindReadiness, base: base, key: key}}
	if c.target != "" {
		checks = append(checks, check{kind: kindScrape, base: base, key: key, target: c.target, marker: c.marker})
	}
	if c.js != "" {
		checks = append(checks, check{kind: kindJavaScript, base: base, key: key, target: c.js, marker: c.jsMarker})
	}
	if c.query != "" {
		checks = append(checks, check{kind: kindSearch, base: base, key: key, target: c.query})
	}
	if c.pw != "" {
		checks = append(checks, check{kind: kindPlaywright, base: c.pw})
	}
	return checks
}
