// Command winres генерирует Windows VERSIONINFO-ресурс (.syso) для cmd/ares:
// go run ./scripts/winres [-arch amd64|arm64|386] [-version V] [-commit SHA] [-out PATH] ...
//
// По умолчанию версия/коммит берутся из git (git describe --tags --always /
// git rev-parse --short HEAD), выход — cmd/ares/rsrc_windows_<arch>.syso
// (gitignored: *.syso). Только stdlib.
package main

import (
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"ares/internal/winres"
)

func main() {
	archFlag := flag.String("arch", "", "target GOARCH: amd64, arm64 or 386 (default: host GOARCH)")
	versionFlag := flag.String("version", "", "version string, e.g. v0.0.0.84 (default: git describe --tags --always, else dev)")
	commitFlag := flag.String("commit", "", "commit hash for Comments (default: git rev-parse --short HEAD)")
	outFlag := flag.String("out", "", "output .syso path (default: cmd/ares/rsrc_windows_<arch>.syso)")
	descFlag := flag.String("description", winres.DefaultFileDescription, "FileDescription")
	productFlag := flag.String("product", winres.DefaultProductName, "ProductName")
	companyFlag := flag.String("company", winres.DefaultCompanyName, "CompanyName")
	copyrightFlag := flag.String("copyright", winres.DefaultLegalCopyright, "LegalCopyright")
	origNameFlag := flag.String("original-filename", winres.DefaultOriginalFilename, "OriginalFilename")
	internalFlag := flag.String("internal-name", winres.DefaultInternalName, "InternalName")
	flag.Parse()

	arch := strings.TrimSpace(*archFlag)
	if arch == "" {
		arch = runtime.GOARCH
	}
	version := strings.TrimSpace(*versionFlag)
	if version == "" {
		version = gitOutput("describe", "--tags", "--always")
	}
	if version == "" {
		version = "dev"
	}
	commit := strings.TrimSpace(*commitFlag)
	if commit == "" {
		commit = gitOutput("rev-parse", "--short", "HEAD")
	}
	out := strings.TrimSpace(*outFlag)
	if out == "" {
		out = winres.DefaultOutputPath(".", arch)
	}

	opts := winres.Options{
		Arch:             arch,
		Version:          version,
		Commit:           commit,
		FileDescription:  *descFlag,
		ProductName:      *productFlag,
		OriginalFilename: *origNameFlag,
		InternalName:     *internalFlag,
		LegalCopyright:   *copyrightFlag,
		CompanyName:      *companyFlag,
	}
	if err := winres.WriteFile(out, opts); err != nil {
		fmt.Fprintf(os.Stderr, "winres: %v\n", err)
		os.Exit(1)
	}
	n := winres.ParseVersion(version)
	fmt.Printf("winres: wrote %s (arch %s, version %s, file version %d.%d.%d.%d)\n",
		filepath.ToSlash(out), arch, version, n[0], n[1], n[2], n[3])
}

// gitOutput выполняет git с аргументами args в текущем каталоге и возвращает
// обрезанный stdout; ошибка или пустой вывод → "".
func gitOutput(args ...string) string {
	cmd := exec.Command("git", args...)
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}
