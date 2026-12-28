package trial

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"ares/internal/selfupdate"
)

func envValue(extraEnv []string, key string) string {
	prefix := key + "="
	for _, kv := range extraEnv {
		if strings.HasPrefix(kv, prefix) {
			return strings.TrimPrefix(kv, prefix)
		}
	}
	return ""
}

func pathInsideDir(parent, child string) bool {
	if strings.TrimSpace(parent) == "" || strings.TrimSpace(child) == "" {
		return false
	}
	p := filepath.Clean(parent) + string(filepath.Separator)
	c := filepath.Clean(child)
	return strings.HasPrefix(c, p)
}

// TestAcceptSmokeFailureKeepsOldProduction: провал любого шага smoke-гейта (roles/doctor)
// оставляет старый рабочий бинарник и фазу built нетронутыми, временный bin/ares.new
// удаляется; exit 1 у doctor с валидным JSON — допустим и не блокирует принятие.
func TestAcceptSmokeFailureKeepsOldProduction(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	cases := []struct {
		name    string
		opt     fakeGoOpts
		wantErr bool
		smokeN  int
	}{
		{"roles exit 1", fakeGoOpts{rolesFail: true}, true, 2},
		{"roles not-json", fakeGoOpts{rolesOut: "not-json"}, true, 2},
		{"roles null", fakeGoOpts{rolesOut: "null"}, true, 2},
		{"roles scalar number", fakeGoOpts{rolesOut: "123"}, true, 2},
		{"roles scalar string", fakeGoOpts{rolesOut: `"hello"`}, true, 2},
		{"doctor empty version", fakeGoOpts{doctorOut: `{"version":""}`}, true, 3},
		{"doctor not-json", fakeGoOpts{doctorOut: "not-json"}, true, 3},
		{"doctor exit 2 with valid json", fakeGoOpts{doctorOut: `{"version":"test"}`, doctorExit: 2}, true, 3},
		{"doctor exit 1 accepted", fakeGoOpts{doctorExit: 1}, false, 3},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			root := initRepoWithEvolution(t)
			seedTrial(t, root, "evolution/x", phaseBuilt, 0)
			stubExecutable(t, func() (string, error) { return productionPath(root), nil })
			f := setupBuildEnv(t, tc.opt)

			rep, err := Accept(context.Background(), root)
			if tc.wantErr {
				if err == nil {
					t.Fatal("Accept вернул nil-ошибку при провале smoke-гейта")
				}
				if rep.OK || rep.Phase != phaseBuilt {
					t.Errorf("report: ok=%v phase=%q", rep.OK, rep.Phase)
				}
				if got, _ := os.ReadFile(productionPath(root)); string(got) != "PRODUCTION OLD" {
					t.Errorf("старый рабочий бинарник изменён: %q", got)
				}
				if fileExists(filepath.Join(root, "bin", expectedExeName("ares.new"))) {
					t.Error("временный bin/ares.new не удалён после провала smoke-гейта")
				}
				if loaded := LoadState(root); loaded.Phase != phaseBuilt || loaded.AcceptedAt != "" {
					t.Errorf("состояние изменилось: %+v", loaded)
				}
				if len(f.smokeCalls) == 0 {
					t.Error("smoke-гейт не запускался (fake runSmokeProcess не вызывался)")
				}
			} else {
				if err != nil {
					t.Fatalf("Accept: %v", err)
				}
				if !rep.OK || rep.Phase != phaseAccepted {
					t.Errorf("report: ok=%v phase=%q", rep.OK, rep.Phase)
				}
				if got, _ := os.ReadFile(productionPath(root)); string(got) != "fake trial binary" {
					t.Errorf("рабочий бинарник не заменён: %q", got)
				}
				if fileExists(filepath.Join(root, "bin", expectedExeName("ares.new"))) {
					t.Error("временный bin/ares.new не удалён после успеха")
				}
				if loaded := LoadState(root); loaded.Phase != phaseAccepted || loaded.AcceptedAt == "" {
					t.Errorf("состояние: %+v", loaded)
				}
			}
			if len(f.smokeCalls) != tc.smokeN {
				t.Errorf("smoke вызовов = %d, want %d", len(f.smokeCalls), tc.smokeN)
			}
			for i, sc := range f.smokeCalls {
				if len(sc.extraEnv) == 0 {
					t.Errorf("smoke call %d без extraEnv (изолированное окружение не передано)", i)
				}
				if envValue(sc.extraEnv, "ARES_HOME") == "" {
					t.Errorf("smoke call %d без ARES_HOME в extraEnv", i)
				}
			}
			if len(f.smokeExtraEnvs) != len(f.smokeCalls) {
				t.Errorf("smokeExtraEnvs=%d smokeCalls=%d", len(f.smokeExtraEnvs), len(f.smokeCalls))
			}
		})
	}
}

// TestAcceptSmokeUsesIsolatedEnvironment: успешный Accept прогоняет smoke-кандидата
// 3 шагами (--version, roles --json, doctor --json) с изолированным ARES_HOME внутри
// временного ares-smoke-*, валидным ARES_AGENTS_FILE в том же каталоге, офлайн-прокси,
// cwd внутри smokeHome; после Accept временный каталог удалён.
func TestAcceptSmokeUsesIsolatedEnvironment(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	root := initRepoWithEvolution(t)
	seedTrial(t, root, "evolution/x", phaseBuilt, 0)
	stubExecutable(t, func() (string, error) { return productionPath(root), nil })
	f := setupBuildEnv(t, fakeGoOpts{})

	rep, err := Accept(context.Background(), root)
	if err != nil || !rep.OK {
		t.Fatalf("Accept: err=%v rep=%+v", err, rep)
	}
	var smoke []fakeSmokeCall
	for _, sc := range f.smokeCalls {
		if strings.Contains(sc.name, "ares.new") {
			smoke = append(smoke, sc)
		}
	}
	if len(smoke) != 3 {
		t.Fatalf("smoke calls for ares.new = %d, want 3: %+v", len(smoke), smoke)
	}
	wantArgs := []string{"--version", "roles", "doctor"}
	parentHome := os.Getenv("ARES_HOME")
	firstHome := ""
	for i, sc := range smoke {
		if len(sc.args) == 0 || sc.args[0] != wantArgs[i] {
			t.Errorf("smoke call %d args = %v, want %q", i, sc.args, wantArgs[i])
			continue
		}
		home := envValue(sc.extraEnv, "ARES_HOME")
		agents := envValue(sc.extraEnv, "ARES_AGENTS_FILE")
		src := envValue(sc.extraEnv, "ARES_SRC_DIR")
		proxy := envValue(sc.extraEnv, "HTTP_PROXY")
		if home == "" || !strings.HasPrefix(filepath.Base(home), "ares-smoke-") {
			t.Errorf("ARES_HOME = %q, want ares-smoke-* temp dir", home)
		}
		if parentHome != "" && filepath.Clean(home) == filepath.Clean(parentHome) {
			t.Errorf("ARES_HOME совпал с ARES_HOME родителя: %q", home)
		}
		if pathInsideDir(root, home) {
			t.Errorf("ARES_HOME внутри root репозитория: %q", home)
		}
		if filepath.Dir(filepath.Clean(agents)) != filepath.Clean(home) {
			t.Errorf("ARES_AGENTS_FILE = %q, want inside ARES_HOME %q", agents, home)
		}
		if !pathInsideDir(home, src) {
			t.Errorf("ARES_SRC_DIR = %q, want inside %q", src, home)
		}
		if !strings.HasPrefix(proxy, "http://127.0.0.1:") {
			t.Errorf("HTTP_PROXY = %q, want http://127.0.0.1:*", proxy)
		}
		if !pathInsideDir(home, sc.cwd) {
			t.Errorf("cwd = %q, want inside ARES_HOME %q", sc.cwd, home)
		}
		if firstHome == "" {
			firstHome = home
		} else if filepath.Clean(home) != filepath.Clean(firstHome) {
			t.Errorf("ARES_HOME менялся между шагами: %q vs %q", home, firstHome)
		}
	}
	if firstHome != "" {
		if _, serr := os.Stat(firstHome); !os.IsNotExist(serr) {
			t.Errorf("временный smokeHome не удалён после Accept: %q (err=%v)", firstHome, serr)
		}
	}
}

const smokeStubSource = `package main

import (
	"encoding/json"
	"fmt"
	"os"
	"time"
)

func report(arg string) {
	path := os.Getenv("STUB_SMOKE_REPORT")
	if path == "" {
		return
	}
	wd, _ := os.Getwd()
	rec := map[string]string{
		"arg":    arg,
		"home":   os.Getenv("ARES_HOME"),
		"agents": os.Getenv("ARES_AGENTS_FILE"),
		"src":    os.Getenv("ARES_SRC_DIR"),
		"data":   os.Getenv("ARES_DATA_DIR"),
		"cwd":    wd,
		"proxy":  os.Getenv("HTTP_PROXY"),
	}
	b, _ := json.Marshal(rec)
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	_, _ = f.Write(append(b, '\n'))
	_ = f.Close()
}

func main() {
	if len(os.Args) < 2 {
		fmt.Println("no args")
		os.Exit(2)
	}
	arg := os.Args[1]
	mode := os.Getenv("STUB_SMOKE_MODE")
	report(arg)
	switch arg {
	case "--version":
		switch mode {
		case "version_bad":
			fmt.Println("broken output without marker")
			os.Exit(2)
		case "version_sleep":
			time.Sleep(30 * time.Second)
			os.Exit(0)
		}
		fmt.Println("ARES\nVersion: smoke-1.0")
		os.Exit(0)
	case "roles":
		switch mode {
		case "roles_bad_json":
			fmt.Println("definitely not json {{{")
			os.Exit(0)
		case "roles_null":
			fmt.Println("null")
			os.Exit(0)
		case "roles_scalar":
			fmt.Println("123")
			os.Exit(0)
		case "roles_nonzero":
			fmt.Println(` + "`" + `[{"name":"worker"}]` + "`" + `)
			os.Exit(1)
		}
		fmt.Println(` + "`" + `[{"name":"worker","mode":"subagent"}]` + "`" + `)
		os.Exit(0)
	case "doctor":
		switch mode {
		case "doctor_empty_version":
			fmt.Println(` + "`" + `{"version":""}` + "`" + `)
			os.Exit(0)
		case "doctor_bad_json":
			fmt.Println("oops not json")
			os.Exit(0)
		case "doctor_exit2":
			fmt.Println(` + "`" + `{"version":"smoke-1.0"}` + "`" + `)
			os.Exit(2)
		}
		fmt.Println(` + "`" + `{"version":"smoke-1.0","ok":false}` + "`" + `)
		os.Exit(1)
	}
	fmt.Println("unknown")
	os.Exit(2)
}
`

type stubSmokeRecord struct {
	Arg    string `json:"arg"`
	Home   string `json:"home"`
	Agents string `json:"agents"`
	Src    string `json:"src"`
	Data   string `json:"data"`
	Cwd    string `json:"cwd"`
	Proxy  string `json:"proxy"`
}

func readSmokeReport(t *testing.T, path string) []stubSmokeRecord {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		t.Fatalf("read report: %v", err)
	}
	var out []stubSmokeRecord
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		var rec stubSmokeRecord
		if jerr := json.Unmarshal([]byte(line), &rec); jerr != nil {
			t.Fatalf("report line не JSON: %v (%q)", jerr, line)
		}
		out = append(out, rec)
	}
	return out
}

// TestSmokeTestCandidateRealProcess — реальный скомпилированный stub-бинарник (без
// подмены runSmokeProcess): проверяет шаги, fail-fast, таймаут, коды выхода, изоляцию
// ARES_HOME/ARES_AGENTS_FILE/cwd и очистку временного каталога.
func TestSmokeTestCandidateRealProcess(t *testing.T) {
	goBin := selfupdate.FindGoBinary()
	if goBin == "" {
		t.Fatal("Go toolchain not found")
	}
	srcDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(srcDir, "stub.go"), []byte(smokeStubSource), 0o644); err != nil {
		t.Fatal(err)
	}
	binDir := t.TempDir()
	binPath := filepath.Join(binDir, expectedExeName("smokestub"))
	res, berr := selfupdate.RunProcessEnv(context.Background(), goBin, []string{"build", "-o", binPath, "stub.go"}, srcDir, 120*time.Second,
		[]string{"GOPROXY=off", "GOSUMDB=off", "GOTOOLCHAIN=local", "CGO_ENABLED=0"})
	if berr != nil || res.TimedOut || res.ExitCode != 0 || !fileExists(binPath) {
		t.Fatalf("build smoke stub: err=%v res=%+v stderr=%s", berr, res, res.Stderr)
	}

	t.Run("ok (doctor exit 1 accepted)", func(t *testing.T) {
		reportPath := filepath.Join(t.TempDir(), "report.jsonl")
		userFakeHome := t.TempDir()
		userAgents := filepath.Join(userFakeHome, "agents.json")
		userAgentsContent := `{"default_agent":"BROKEN_AGENT_NOT_EXIST"}`
		if err := os.WriteFile(filepath.Join(userFakeHome, "keep.txt"), []byte("keep"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(userAgents, []byte(userAgentsContent), 0o644); err != nil {
			t.Fatal(err)
		}
		t.Setenv("STUB_SMOKE_REPORT", reportPath)
		t.Setenv("STUB_SMOKE_MODE", "")
		t.Setenv("ARES_HOME", userFakeHome)
		t.Setenv("ARES_AGENTS_FILE", userAgents)

		if err := smokeTestCandidate(context.Background(), binPath); err != nil {
			t.Fatalf("smokeTestCandidate: %v", err)
		}
		recs := readSmokeReport(t, reportPath)
		if len(recs) != 3 {
			t.Fatalf("report records = %d, want 3: %+v", len(recs), recs)
		}
		wantArgs := []string{"--version", "roles", "doctor"}
		home := ""
		for i, rec := range recs {
			if rec.Arg != wantArgs[i] {
				t.Errorf("rec[%d].arg = %q, want %q", i, rec.Arg, wantArgs[i])
			}
			if rec.Home == "" || !strings.HasPrefix(filepath.Base(rec.Home), "ares-smoke-") {
				t.Errorf("rec[%d].home = %q, want ares-smoke-* temp dir", i, rec.Home)
			}
			if filepath.Clean(rec.Home) == filepath.Clean(userFakeHome) {
				t.Errorf("rec[%d].home совпал с пользовательским ARES_HOME: %q", i, rec.Home)
			}
			if filepath.Dir(filepath.Clean(rec.Agents)) != filepath.Clean(rec.Home) {
				t.Errorf("rec[%d].agents = %q, want inside %q", i, rec.Agents, rec.Home)
			}
			if !pathInsideDir(rec.Home, rec.Cwd) {
				t.Errorf("rec[%d].cwd = %q, want inside %q", i, rec.Cwd, rec.Home)
			}
			if !pathInsideDir(rec.Home, rec.Src) {
				t.Errorf("rec[%d].src = %q, want inside %q", i, rec.Src, rec.Home)
			}
			if !pathInsideDir(rec.Home, rec.Data) {
				t.Errorf("rec[%d].data = %q, want inside %q", i, rec.Data, rec.Home)
			}
			if !strings.HasPrefix(rec.Proxy, "http://127.0.0.1:") {
				t.Errorf("rec[%d].proxy = %q, want http://127.0.0.1:*", i, rec.Proxy)
			}
			if home == "" {
				home = rec.Home
			} else if filepath.Clean(rec.Home) != filepath.Clean(home) {
				t.Errorf("rec[%d].home = %q, want same as %q", i, rec.Home, home)
			}
		}
		if _, serr := os.Stat(home); !os.IsNotExist(serr) {
			t.Errorf("smokeHome не удалён после smokeTestCandidate: %q (err=%v)", home, serr)
		}
		// Изоляция: пользовательские файлы не тронуты и новых не появилось.
		entries, rerr := os.ReadDir(userFakeHome)
		if rerr != nil {
			t.Fatal(rerr)
		}
		if len(entries) != 2 {
			names := make([]string, 0, len(entries))
			for _, e := range entries {
				names = append(names, e.Name())
			}
			t.Errorf("userFakeHome entries = %v, want exactly keep.txt and agents.json", names)
		}
		if got, _ := os.ReadFile(userAgents); string(got) != userAgentsContent {
			t.Errorf("пользовательский agents.json изменён: %q", got)
		}
		if got, _ := os.ReadFile(filepath.Join(userFakeHome, "keep.txt")); string(got) != "keep" {
			t.Errorf("keep.txt изменён: %q", got)
		}
	})

	failCases := []struct {
		name     string
		mode     string
		wantRecs int
		timeout  time.Duration
	}{
		{"version_bad", "version_bad", 1, 0},
		{"version_sleep", "version_sleep", 1, 2 * time.Second},
		{"roles_bad_json", "roles_bad_json", 2, 0},
		{"roles_null", "roles_null", 2, 0},
		{"roles_scalar", "roles_scalar", 2, 0},
		{"roles_nonzero", "roles_nonzero", 2, 0},
		{"doctor_empty_version", "doctor_empty_version", 3, 0},
		{"doctor_exit2", "doctor_exit2", 3, 0},
	}
	for _, tc := range failCases {
		t.Run(tc.name, func(t *testing.T) {
			reportPath := filepath.Join(t.TempDir(), "report.jsonl")
			t.Setenv("STUB_SMOKE_REPORT", reportPath)
			t.Setenv("STUB_SMOKE_MODE", tc.mode)
			if tc.timeout > 0 {
				prev := smokeVersionTimeout
				smokeVersionTimeout = tc.timeout
				t.Cleanup(func() { smokeVersionTimeout = prev })
			}
			start := time.Now()
			err := smokeTestCandidate(context.Background(), binPath)
			elapsed := time.Since(start)
			if err == nil {
				t.Fatalf("smokeTestCandidate вернул nil для mode=%s", tc.mode)
			}
			if strings.TrimSpace(err.Error()) == "" {
				t.Error("пустой текст ошибки")
			}
			if tc.timeout > 0 && elapsed >= 6*time.Second {
				t.Errorf("таймаут smoke-шага ждал %s, want < 6s (не должен ждать 30s)", elapsed)
			}
			recs := readSmokeReport(t, reportPath)
			if len(recs) != tc.wantRecs {
				t.Errorf("report records = %d, want %d (fail-fast): %+v", len(recs), tc.wantRecs, recs)
			}
			for _, rec := range recs {
				if _, serr := os.Stat(rec.Home); !os.IsNotExist(serr) {
					t.Errorf("smokeHome не удалён после ошибки: %q (err=%v)", rec.Home, serr)
				}
			}
		})
	}

	t.Run("canceled ctx before start", func(t *testing.T) {
		reportPath := filepath.Join(t.TempDir(), "report.jsonl")
		t.Setenv("STUB_SMOKE_REPORT", reportPath)
		t.Setenv("STUB_SMOKE_MODE", "")
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		start := time.Now()
		err := smokeTestCandidate(ctx, binPath)
		elapsed := time.Since(start)
		if err == nil {
			t.Fatal("smokeTestCandidate с отменённым ctx вернул nil")
		}
		if elapsed >= time.Second {
			t.Errorf("отменённый ctx обработан за %s, want < 1s", elapsed)
		}
		if _, serr := os.Stat(reportPath); !os.IsNotExist(serr) {
			t.Errorf("при отменённом ctx процесс запускался (report создан): %v", serr)
		}
	})
}
