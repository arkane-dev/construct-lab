package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// freeze.py on a made-up environment: a Windows-only dependency keeps its marker, an
// extra's clause goes, and a package installed by name stays unmarked.
func TestFreezeKeepsMarkers(t *testing.T) {
	py, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("no python3")
	}
	site := t.TempDir()
	dist := func(name, version string, requested bool, requires ...string) {
		d := filepath.Join(site, name+"-"+version+".dist-info")
		os.MkdirAll(d, 0o755)
		meta := "Metadata-Version: 2.1\nName: " + name + "\nVersion: " + version + "\n"
		for _, r := range requires {
			meta += "Requires-Dist: " + r + "\n"
		}
		os.WriteFile(filepath.Join(d, "METADATA"), []byte(meta), 0o644)
		if requested {
			os.WriteFile(filepath.Join(d, "REQUESTED"), nil, 0o644)
		}
	}
	dist("mlflow", "3.0", true, "docker>=7", "waitress; platform_system == 'Windows'", "colorama; sys_platform == 'win32'")
	dist("docker", "7.2", false, "pywin32>=304; sys_platform == 'win32'")
	dist("psutil", "7.0", false, `pywin32; os_name == "nt" and extra == "dev"`)
	dist("pywin32", "312", false)
	dist("waitress", "3.0", false)
	dist("colorama", "0.4", true)

	cmd := exec.Command(py, "-I", "-c", "import sys; sys.path.insert(0, sys.argv[1]); exec(sys.argv[2])", site, freezeCode)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	lines := map[string]string{}
	for _, l := range strings.Split(strings.TrimSpace(string(out)), "\n")[1:] {
		name, _, _ := strings.Cut(l, "==")
		lines[name] = l
	}
	for name, want := range map[string]string{
		"mlflow":   "mlflow==3.0",
		"docker":   "docker==7.2",
		"colorama": "colorama==0.4",
		"waitress": `waitress==3.0 ; (platform_system == 'Windows')`,
		"pywin32":  `pywin32==312 ; (os_name == "nt") or (sys_platform == 'win32')`,
	} {
		if lines[name] != want {
			t.Errorf("%s: got %q, want %q", name, lines[name], want)
		}
	}
}
