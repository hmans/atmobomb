package main

import (
	_ "embed"
	"fmt"
	"os"
	"strings"

	"github.com/pelletier/go-toml/v2"
)

//go:embed atombomb.example.toml
var defaults []byte

type rule struct {
	ID, Name, Instructions, Icon string
	Threshold                    float64
}

type policy struct {
	Handle string
	Model  string
	Rules  []rule
}

func config(path string) (policy, error) {
	explicit := path != ""
	if !explicit {
		path = "atombomb.toml"
	}
	b, err := os.ReadFile(path)
	if !explicit && os.IsNotExist(err) {
		return embeddedPolicy()
	}
	if err != nil {
		return policy{}, err
	}
	return parsePolicy(b)
}

func embeddedPolicy() (policy, error) {
	p, err := parsePolicy(defaults)
	// A build machine's account must never become the default for other users.
	p.Handle = ""
	return p, err
}

func parsePolicy(b []byte) (policy, error) {
	var p policy
	if err := toml.Unmarshal(b, &p); err != nil {
		return p, err
	}
	p.Handle = strings.TrimSpace(p.Handle)
	if p.Model == "" || len(p.Rules) == 0 {
		return p, fmt.Errorf("missing model or rules")
	}
	seen := map[string]bool{}
	for _, r := range p.Rules {
		if seen[r.ID] || r.ID == "" || r.Name == "" || r.Instructions == "" || !(r.Threshold > 0 && r.Threshold <= 1) {
			return p, fmt.Errorf("invalid rule %q", r.ID)
		}
		seen[r.ID] = true
	}
	return p, nil
}
