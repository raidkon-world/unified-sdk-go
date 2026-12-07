package ufsr

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func phpBootstrapPath(t *testing.T) string {
	t.Helper()
	candidates := []string{
		filepath.Clean(filepath.Join("..", "..", "..", "php", "tests", "ufsr", "bootstrap.php")),
		"/var/www/zetep/zetep-workspace/server/module-data-bridge/ext/raidkon-unified/sdk/php/tests/ufsr/bootstrap.php",
	}
	for _, c := range candidates {
		if _, err := os.Stat(c); err == nil {
			return c
		}
	}
	t.Skip("php ufsr bootstrap missing")
	return ""
}

func buildImageViaPHP(t *testing.T, dest string, files map[string]string) {
	t.Helper()
	if _, err := exec.LookPath("php"); err != nil {
		t.Skip("php not installed")
	}
	bootstrap := phpBootstrapPath(t)
	var b strings.Builder
	fmt.Fprintf(&b, "<?php\nrequire %s;\n", strconv.Quote(bootstrap))
	b.WriteString("use raidkon\\unified\\fs\\RegistryFiles;\nuse raidkon\\unified\\fs\\provider\\ufsr\\UfsrFs;\n")
	fmt.Fprintf(&b, "$fs = UfsrFs::fromFile(%s, allowWrite: true);\n", strconv.Quote(dest))
	b.WriteString("$r = new RegistryFiles();\n$r->addDir('', 0, 0, 0755);\n")
	for path, content := range files {
		fmt.Fprintf(&b, "$r->addFile(%s, 0, 0, 0644, %d);\n", strconv.Quote(path), len(content))
	}
	b.WriteString("$fs->initRegistryFiles($r);\n")
	for path, content := range files {
		fmt.Fprintf(&b, "$fs->putContent($fs->getRootDir().'/%s', %s);\n", path, strconv.Quote(content))
	}
	script := filepath.Join(filepath.Dir(dest), "pack.php")
	if err := os.WriteFile(script, []byte(b.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	defer os.Remove(script)
	out, err := exec.Command("php", script).CombinedOutput()
	if err != nil {
		t.Fatalf("php pack: %v\n%s", err, out)
	}
}
