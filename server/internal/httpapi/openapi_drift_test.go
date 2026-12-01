package httpapi

import (
	"os"
	"regexp"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

type openAPISpec struct {
	Paths map[string]map[string]any `yaml:"paths"`
}

func TestOpenAPIDrift(t *testing.T) {
	source, err := os.ReadFile("api.go")
	if err != nil {
		t.Fatalf("read api.go: %v", err)
	}
	routePattern := regexp.MustCompile(`mux\.HandleFunc\("([A-Z]+) (/api/v1/[^"]+)"`)
	routes := map[string]bool{}
	for _, match := range routePattern.FindAllStringSubmatch(string(source), -1) {
		method := strings.ToLower(match[1])
		path := strings.Replace(match[2], "/api/v1", "", 1)
		routes[method+" "+path] = true
	}
	if len(routes) < 100 {
		t.Fatalf("parsed only %d routes; route parser is out of date", len(routes))
	}

	specBytes, err := os.ReadFile("../../../docs/openapi.yaml")
	if err != nil {
		t.Fatalf("read openapi: %v", err)
	}
	var spec openAPISpec
	if err := yaml.Unmarshal(specBytes, &spec); err != nil {
		t.Fatalf("parse openapi: %v", err)
	}
	documented := map[string]bool{}
	for path, operations := range spec.Paths {
		if strings.HasPrefix(path, "/health/") {
			continue // infrastructure endpoints intentionally documented but outside /api/v1
		}
		for method := range operations {
			switch method {
			case "get", "post", "patch", "put", "delete":
				documented[method+" "+path] = true
			}
		}
	}

	missingInDocs := []string{}
	for route := range routes {
		if !documented[route] {
			missingInDocs = append(missingInDocs, route)
		}
	}
	missingInCode := []string{}
	for route := range documented {
		if !routes[route] {
			missingInCode = append(missingInCode, route)
		}
	}
	if len(missingInDocs) > 0 {
		t.Fatalf("routes missing from docs/openapi.yaml:\n  %s", strings.Join(missingInDocs, "\n  "))
	}
	if len(missingInCode) > 0 {
		t.Fatalf("OpenAPI operations with no route in api.go:\n  %s", strings.Join(missingInCode, "\n  "))
	}
}
