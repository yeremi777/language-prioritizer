package docs

import (
	"bytes"
	"os"
	"slices"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestEmbeddedContract(t *testing.T) {
	data, err := os.ReadFile("openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(data, Spec()) {
		t.Fatal("embedded contract differs from source")
	}
	for _, part := range [][]byte{[]byte("openapi: 3.1.0"), []byte("/healthz:"), []byte("Hello World"), []byte("/api/v1/languages:"), []byte("/api/v1/auth/register:"), []byte("/api/v1/auth/login:"), []byte("/api/v1/auth/logout:"), []byte("/api/v1/me:"), []byte("x-session-hash")} {
		if !bytes.Contains(data, part) {
			t.Fatalf("contract missing %s", part)
		}
	}
}

func TestEveryOperationHasOneDeclaredTag(t *testing.T) {
	var spec struct {
		Tags []struct {
			Name        string `yaml:"name"`
			Description string `yaml:"description"`
		} `yaml:"tags"`
		Paths map[string]map[string]struct {
			Tags []string `yaml:"tags"`
		} `yaml:"paths"`
	}
	if err := yaml.Unmarshal(Spec(), &spec); err != nil {
		t.Fatal(err)
	}
	var declared []string
	for _, tag := range spec.Tags {
		if tag.Description == "" {
			t.Errorf("tag %s has no description", tag.Name)
		}
		declared = append(declared, tag.Name)
	}
	used := map[string]bool{}
	for path, ops := range spec.Paths {
		for method, op := range ops {
			if len(op.Tags) != 1 || !slices.Contains(declared, op.Tags[0]) {
				t.Errorf("%s %s has tags %v, want one of %v", method, path, op.Tags, declared)
				continue
			}
			used[op.Tags[0]] = true
		}
	}
	for _, name := range declared {
		if !used[name] {
			t.Errorf("tag %s is declared but unused", name)
		}
	}
}
