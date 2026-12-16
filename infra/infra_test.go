package infra_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

func readFile(t *testing.T, relPath string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.FromSlash(relPath))
	if err != nil {
		t.Fatalf("expected file %s to exist: %v", relPath, err)
	}
	return string(b)
}

func TestTerraformModularStructureAndSecurity(t *testing.T) {
	required := []string{
		"terraform/versions.tf",
		"terraform/variables.tf",
		"terraform/main.tf",
		"terraform/outputs.tf",
		"terraform/terraform.tfvars.example",
		"terraform/modules/vpc/main.tf",
		"terraform/modules/vpc/variables.tf",
		"terraform/modules/vpc/outputs.tf",
		"terraform/modules/s3/main.tf",
		"terraform/modules/s3/variables.tf",
		"terraform/modules/s3/outputs.tf",
		"terraform/modules/compute/main.tf",
		"terraform/modules/compute/variables.tf",
		"terraform/modules/compute/outputs.tf",
	}
	for _, f := range required {
		_ = readFile(t, f)
	}

	rootMain := readFile(t, "terraform/main.tf")
	for _, mod := range []string{`module "vpc"`, `module "s3"`, `module "compute"`} {
		if !strings.Contains(rootMain, mod) {
			t.Errorf("terraform/main.tf missing %s", mod)
		}
	}

	vpcMain := readFile(t, "terraform/modules/vpc/main.tf")
	for _, want := range []string{"aws_vpc", "aws_subnet", "aws_internet_gateway", "aws_security_group", "from_port   = 80", "from_port   = 443", "from_port   = 22"} {
		if !strings.Contains(vpcMain, want) {
			t.Errorf("vpc module missing expected resource/rule: %s", want)
		}
	}

	s3Main := readFile(t, "terraform/modules/s3/main.tf")
	for _, want := range []string{"aws_s3_bucket", "aws_s3_bucket_public_access_block", "block_public_acls", "aws_s3_bucket_lifecycle_configuration", "GLACIER"} {
		if !strings.Contains(s3Main, want) {
			t.Errorf("s3 module missing expected resource/config: %s", want)
		}
	}

	computeMain := readFile(t, "terraform/modules/compute/main.tf")
	for _, want := range []string{"aws_iam_role", "aws_iam_instance_profile", "s3:PutObject", "aws_instance"} {
		if !strings.Contains(computeMain, want) {
			t.Errorf("compute module missing expected resource/policy: %s", want)
		}
	}
	if strings.Contains(computeMain, `Resource = "*"`) || strings.Contains(computeMain, `"*"`) && strings.Contains(computeMain, "s3:*") {
		t.Errorf("compute IAM policy must be least-privilege, not wildcard s3:*")
	}
}

func TestAnsibleBootstrapPlaybookValidYAML(t *testing.T) {
	content := readFile(t, "ansible/bootstrap-k3s.yml")
	var plays []map[string]any
	if err := yaml.Unmarshal([]byte(content), &plays); err != nil {
		t.Fatalf("bootstrap-k3s.yml is not valid YAML: %v", err)
	}
	if len(plays) == 0 {
		t.Fatal("bootstrap-k3s.yml must contain at least one play")
	}

	for _, keyword := range []string{"docker", "k3s", "kubeconfig"} {
		if !strings.Contains(strings.ToLower(content), keyword) {
			t.Errorf("bootstrap-k3s.yml missing expected setup keyword: %s", keyword)
		}
	}

	_ = readFile(t, "ansible/inventory.ini.example")
	_ = readFile(t, "ansible/ansible.cfg")
}
