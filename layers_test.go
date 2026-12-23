package main

import (
	"bytes"
	"encoding/json"
	"io"
	"os/exec"
	"testing"
)

const modulePath = "github.com/devcxl/coding-plan-usage"

// layerOf declares the architectural layer of every Go package in this
// module. Higher layers may depend on lower layers only. Keep this table and
// docs/package-dependency-graph.md in sync.
var layerOf = map[string]int{
	modulePath:                         2, // L2: app + UI + entry point
	modulePath + "/internal/providers": 1, // L1: provider HTTP adapters
	modulePath + "/internal/config":    1, // L1: local credential/config adapters
	modulePath + "/internal/model":     0, // L0: pure domain types/helpers
}

type listedPackage struct {
	ImportPath string
	Imports    []string
}

func listModulePackages(t *testing.T) []listedPackage {
	t.Helper()
	cmd := exec.Command("go", "list", "-json", "./...")
	out, err := cmd.Output()
	if err != nil {
		var stderr bytes.Buffer
		if ee, ok := err.(*exec.ExitError); ok {
			stderr.Write(ee.Stderr)
		}
		t.Fatalf("go list -json ./... failed: %v\n%s", err, stderr.String())
	}
	var pkgs []listedPackage
	dec := json.NewDecoder(bytes.NewReader(out))
	for {
		var p listedPackage
		if err := dec.Decode(&p); err == io.EOF {
			break
		} else if err != nil {
			t.Fatalf("decode go list output: %v", err)
		}
		pkgs = append(pkgs, p)
	}
	if len(pkgs) == 0 {
		t.Fatal("go list returned no packages")
	}
	return pkgs
}

func TestPackageDependencyLayers(t *testing.T) {
	pkgs := listModulePackages(t)
	seen := make(map[string]bool, len(pkgs))
	for _, p := range pkgs {
		seen[p.ImportPath] = true
		from, ok := layerOf[p.ImportPath]
		if !ok {
			t.Errorf("package %s is not assigned to a layer in layerOf", p.ImportPath)
			continue
		}
		for _, imp := range p.Imports {
			if !isModulePackage(imp) {
				continue
			}
			to, ok := layerOf[imp]
			if !ok {
				t.Errorf("%s imports %s, which has no layer assignment", p.ImportPath, imp)
				continue
			}
			if from <= to {
				t.Errorf("layer inversion: %s (L%d) imports %s (L%d); dependencies must go to a strictly lower layer", p.ImportPath, from, imp, to)
			}
		}
	}
	for path := range layerOf {
		if !seen[path] {
			t.Errorf("layerOf lists package %s, but it is not present in the module", path)
		}
	}
}

func isModulePackage(path string) bool {
	return path == modulePath || len(path) > len(modulePath) && path[:len(modulePath)+1] == modulePath+"/"
}
