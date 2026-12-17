package main

import (
	"bytes"
	_ "embed"
	"fmt"
	"math"
	"os"
	"strings"

	"github.com/pelletier/go-toml/v2"
)

//go:embed atmobomb.example.toml
var defaults []byte

type rule struct {
	ID, Name, Instructions string
	Icon                   string // Accepted but ignored in existing configs.
	Threshold              float64
}

type imageOptions struct {
	VectorBudget float64 `toml:"embedding_budget_usd"`
	MemeBudget   float64 `toml:"meme_budget_usd"`
	Enabled      bool
	Model        string
	MaxDimension int `toml:"max_dimension"`
	Cache        bool
	Similarity   struct {
		Enabled  bool
		Distance int `toml:"max_hamming_distance"`
	}
}
type memeRule struct {
	Name, Action string
	Icon         string // Accepted but ignored in existing configs.
}

type policy struct {
	ThemeBudget float64 `toml:"theme_budget_usd"`
	Memes       []memeRule
	preferences map[string]string
	Budget      limits
	Images      imageOptions
	Handle      string
	Model       string
	Rules       []rule
}

func config(path string) (policy, error) {
	explicit := path != ""
	if !explicit {
		path = "atmobomb.toml"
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
	p.Budget = limits{Run: .25, Day: 1, Month: 5}
	p.ThemeBudget = .03
	p.Images.Enabled = true
	p.Images.MemeBudget = .05
	p.Images.VectorBudget = .02
	p.Images.MaxDimension = 768
	p.Images.Cache = true
	p.Images.Similarity.Enabled = true
	p.Images.Similarity.Distance = 8
	if err := toml.NewDecoder(bytes.NewReader(b)).DisallowUnknownFields().Decode(&p); err != nil {
		return p, err
	}
	if p.Images.Model == "" {
		p.Images.Model = p.Model
	}
	for _, v := range []float64{p.Budget.Run, p.Budget.Day, p.Budget.Month, p.ThemeBudget, p.Images.VectorBudget, p.Images.MemeBudget} {
		if math.IsNaN(v) || v < 0 || v > 100000 {
			return p, fmt.Errorf("invalid budget")
		}
	}
	if p.Images.MaxDimension < 64 || p.Images.MaxDimension > 1536 || p.Images.Similarity.Distance < 0 || p.Images.Similarity.Distance > 16 {
		return p, fmt.Errorf("invalid image settings")
	}
	p.Handle = strings.TrimSpace(p.Handle)
	if p.Model == "" || len(p.Rules) == 0 {
		return p, fmt.Errorf("missing model or rules")
	}
	names := map[string]bool{}
	for _, r := range p.Memes {
		id := templateKey(r.Name)
		if id == "" || names[id] || (r.Action != "suggest" && r.Action != "ignore") {
			return p, fmt.Errorf("invalid meme rule %q", r.Name)
		}
		names[id] = true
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
