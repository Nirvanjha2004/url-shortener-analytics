package k8s_test

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

func TestKubernetesManifestsAndCICD(t *testing.T) {
	manifests := []string{
		"namespace.yaml",
		"configmap.yaml",
		"secrets.example.yaml",
		"redirect-api-deployment.yaml",
		"redirect-api-service.yaml",
		"redirect-api-hpa.yaml",
		"analytics-worker-deployment.yaml",
		"analytics-worker-service.yaml",
		"ingress.yaml",
	}

	for _, name := range manifests {
		raw, err := os.ReadFile(name)
		if err != nil {
			t.Fatalf("expected manifest k8s/%s to exist: %v", name, err)
		}
		dec := yaml.NewDecoder(bytes.NewReader(raw))
		var doc map[string]any
		if err := dec.Decode(&doc); err != nil {
			t.Fatalf("k8s/%s invalid YAML: %v", name, err)
		}
		if doc["apiVersion"] == nil || doc["kind"] == nil {
			t.Fatalf("k8s/%s missing apiVersion or kind", name)
		}
	}

	deployBytes, _ := os.ReadFile("redirect-api-deployment.yaml")
	deploy := string(deployBytes)
	for _, want := range []string{"RollingUpdate", "maxUnavailable: 0", "readinessProbe", "livenessProbe", "/healthz", "/metrics"} {
		if !strings.Contains(deploy, want) {
			t.Errorf("redirect-api-deployment.yaml missing %q", want)
		}
	}

	// Verify GitHub Actions CI/CD workflow
	ciBytes, err := os.ReadFile(filepath.Join("..", ".github", "workflows", "ci-cd.yml"))
	if err != nil {
		t.Fatalf("expected .github/workflows/ci-cd.yml to exist: %v", err)
	}
	var wf map[string]any
	if err := yaml.Unmarshal(ciBytes, &wf); err != nil {
		t.Fatalf(".github/workflows/ci-cd.yml invalid YAML: %v", err)
	}
	ciStr := string(ciBytes)
	for _, want := range []string{"go test", "golangci-lint", "trivy", "kubectl rollout status"} {
		if !strings.Contains(ciStr, want) {
			t.Errorf(".github/workflows/ci-cd.yml missing %q", want)
		}
	}

	// Verify Dockerfiles and k6 loadtest exist
	for _, rel := range []string{
		filepath.Join("..", "Dockerfile.redirect-api"),
		filepath.Join("..", "Dockerfile.analytics-worker"),
		filepath.Join("..", "loadtest", "redirect_zipf.js"),
		filepath.Join("..", "monitoring", "prometheus.yml"),
		filepath.Join("..", "monitoring", "grafana-dashboard.json"),
	} {
		if _, err := os.Stat(rel); err != nil {
			t.Fatalf("expected %s to exist: %v", rel, err)
		}
	}
}
