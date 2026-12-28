package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"net/url"
	"os"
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

func parseConfig(args []string, lookup func(string) (string, bool)) (config, error) {
	var c config
	fs := flag.NewFlagSet("exporter", flag.ContinueOnError)
	path := fs.String("config", "", "Path to a YAML configuration file")
	fs.StringVar(&c.listen, "listen", defaultListen, "HTTP listen address")
	fs.StringVar(&c.api, "api", "http://127.0.0.1:3002", "Firecrawl base URL")
	fs.StringVar(&c.target, "scrape-url", "", "URL to extract without cache")
	fs.StringVar(&c.marker, "expect", "", "Required substring in extracted Markdown")
	fs.StringVar(&c.js, "js-url", "", "URL with a JavaScript-generated marker")
	fs.StringVar(&c.jsMarker, "js-expect", "", "Required rendered substring")
	fs.StringVar(&c.query, "search", "", "Web search query")
	fs.StringVar(&c.pw, "playwright", "", "Playwright service base URL")
	fs.DurationVar(&c.interval, "interval", 5*time.Minute, "Delay between runs of each probe")
	fs.DurationVar(&c.timeout, "timeout", 30*time.Second, "Deadline per request")

	if err := fs.Parse(args); err != nil {
		return config{}, err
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
		source := env
		if !ok {
			value, ok = file[name]
			source = name
		}
		if ok {
			if err := fs.Set(name, value); err != nil {
				return config{}, fmt.Errorf("%s: %w", source, err)
			}
		}
	}
	c.key, _ = lookup("FIRECRAWL_API_KEY")
	return c, c.validate()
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

func (c config) validate() error {
	if c.interval <= 0 || c.timeout <= 0 {
		return errors.New("expected positive durations")
	}
	if c.listen == "" {
		return errors.New("missing listen address")
	}
	if (c.js == "") != (c.jsMarker == "") || (c.marker != "" && c.target == "") {
		return errors.New("pair -js-url with -js-expect and use -expect only with -scrape-url")
	}
	if c.api == "" {
		return errors.New("missing API URL")
	}
	for _, addr := range []string{c.api, c.pw, c.target, c.js} {
		if addr == "" {
			continue
		}
		u, err := url.Parse(addr)
		if err != nil || u.Hostname() == "" || u.User != nil || (u.Scheme != "https" && u.Scheme != "http") {
			return errors.New("expected HTTP(S) URLs without credentials")
		}
	}
	return nil
}

func (c config) checks() []check {
	base := strings.TrimRight(c.api, "/")
	key := c.key
	checks := []check{{kind: "readiness", base: base, key: key}}
	if c.target != "" {
		checks = append(checks, check{"scrape", base, key, c.target, c.marker})
	}
	if c.js != "" {
		checks = append(checks, check{"javascript", base, key, c.js, c.jsMarker})
	}
	if c.query != "" {
		checks = append(checks, check{"search", base, key, c.query, ""})
	}
	if c.pw != "" {
		checks = append(checks, check{kind: "playwright", base: strings.TrimRight(c.pw, "/")})
	}
	return checks
}
