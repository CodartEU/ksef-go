// Package examples_test compiles the quick start of the README and the examples
// the way users of the SDK do: in a module of their own.
package examples_test

import (
	"context"
	"encoding/xml"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

// TestSeparateModule_Compiles fails if the quick start or an example needs
// something that only this module may import.
func TestSeparateModule_Compiles(t *testing.T) {
	t.Parallel()
	goCommand(t.Context(), t, separateModule(t), "vet", "./...")
}

// TestIntegration_QuickStart runs the quick start, from the login to the UPO. It
// needs no account, because its company is made up and its certificate
// self-signed:
//
//	KSEF_INTEGRATION=true go test -run Integration ./examples
func TestIntegration_QuickStart(t *testing.T) {
	t.Parallel()
	if os.Getenv("KSEF_INTEGRATION") != "true" {
		t.Skip("set KSEF_INTEGRATION=true to run the quick start against the KSeF test environment")
	}
	dir := separateModule(t)
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	defer cancel()
	t.Log(goCommand(ctx, t, dir, "run", "./quickstart"))

	upo, err := os.ReadFile(filepath.Join(dir, "upo.xml")) //nolint:gosec // directory of the test
	if err != nil {
		t.Fatal(err)
	}
	var root struct {
		XMLName xml.Name `xml:"Potwierdzenie"`
	}
	if err := xml.Unmarshal(upo, &root); err != nil {
		t.Errorf("upo.xml is no UPO: %v", err)
	}
}

// separateModule returns the directory of a new module with the quick start and
// the examples. Its path must not begin with that of the SDK, or Go would let it
// import the internal packages.
func separateModule(t *testing.T) string {
	t.Helper()
	sdk, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	goMod, err := os.ReadFile(filepath.Join(sdk, "go.mod")) //nolint:gosec // directory of the SDK
	if err != nil {
		t.Fatal(err)
	}
	goVersion := regexp.MustCompile(`(?m)^go .+$`).Find(goMod)
	writeFile(t, filepath.Join(dir, "go.mod"), fmt.Sprintf(`module example.com/user

%s

require github.com/CodartEU/ksef-go v0.0.0

replace github.com/CodartEU/ksef-go => %q
`, goVersion, sdk))

	writeFile(t, filepath.Join(dir, "quickstart", "main.go"), quickStart(t, filepath.Join(sdk, "README.md")))
	examples, err := filepath.Glob("*/main.go")
	if err != nil || len(examples) == 0 {
		t.Fatalf("no examples found, error %v", err)
	}
	for _, path := range examples {
		source, err := os.ReadFile(path) //nolint:gosec // found above
		if err != nil {
			t.Fatal(err)
		}
		writeFile(t, filepath.Join(dir, path), string(source))
	}
	return dir
}

// quickStart returns the program in the section "Quick start" of the README.
func quickStart(t *testing.T, readme string) string {
	t.Helper()
	text, err := os.ReadFile(readme) //nolint:gosec // README of the SDK
	if err != nil {
		t.Fatal(err)
	}
	_, section, _ := strings.Cut(string(text), "\n## Quick start\n")
	section, _, _ = strings.Cut(section, "\n## ")
	_, code, _ := strings.Cut(section, "\n```go\n")
	code, _, found := strings.Cut(code, "\n```\n")
	if !found {
		t.Fatal("the README has no Go program in the section Quick start")
	}
	return code + "\n"
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil { //nolint:gosec // directory of the test
		t.Fatal(err)
	}
}

// goCommand runs the go command in dir and returns its output.
func goCommand(ctx context.Context, t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.CommandContext(ctx, "go", args...) //nolint:gosec // arguments of the test
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOWORK=off", "GOFLAGS=")
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("go %s: %v\n%s", strings.Join(args, " "), err, output)
	}
	return string(output)
}
