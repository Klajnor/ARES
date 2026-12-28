package cli

// evalScenario — встроенный офлайн-проверяемый сценарий `ares eval`.
//   - "code": модель правит fix.go в изолированной папке; после её хода харнесс пишет
//     скрытый zz_verify_test.go и запускает настоящий `go test` (GOPROXY=off и др.);
//   - "review": модель только читает fix.go и пишет ответ; засчитывается, если файл
//     фикстуры не изменён и финальный текст содержит по термину из каждой группы
//     ExpectGroups (case-insensitive).
type evalScenario struct {
	ID           string
	Kind         string            // "code" или "review"
	Prompt       string            // задача модели (уже с указанием рабочей папки и без git)
	Files        map[string]string // файлы фикстуры относительно scenarioDir
	VerifyTest   string            // только code: содержимое zz_verify_test.go (пакет scen)
	ExpectGroups [][]string        // только review: группы терминов-синонимов
}

const evalScenarioGoMod = "module scen\n\ngo 1.27\n"

const evalCodePromptBase = " Работай в текущей рабочей папке. Исправь решение с помощью инструмента edit (или self_write) прямо в файле fix.go и прочитай файл, чтобы проверить результат. Это изолированная мини-папка для проверки навыка, не репозиторий ARES: НЕ используй git/self_branch/self_commit и НЕ запускай shell_exec — автоматическая проверка будет выполнена после твоего финального ответа."

func evalScenarios() []evalScenario {
	return []evalScenario{
		{
			ID:   "code_sum_range",
			Kind: "code",
			Prompt: "В текущей рабочей папке находится Go-файл `fix.go` с функцией `SumRange(nums []int) int`. " +
				"Она должна возвращать сумму ВСЕХ элементов среза `nums` (для пустого или nil-среза — 0). " +
				"Сейчас в функции ошибка." + evalCodePromptBase,
			Files: map[string]string{
				"go.mod": evalScenarioGoMod,
				"fix.go": `package scen

// SumRange возвращает сумму всех элементов среза.
func SumRange(nums []int) int {
	sum := 0
	for i := 0; i < len(nums)-1; i++ {
		sum += nums[i]
	}
	return sum
}
`,
			},
			VerifyTest: `package scen

import "testing"

func TestSumRangeVerify(t *testing.T) {
	cases := []struct {
		name string
		in   []int
		want int
	}{
		{"basic", []int{1, 2, 3}, 6},
		{"mixed", []int{-5, 5, 10}, 10},
		{"nil", nil, 0},
		{"empty", []int{}, 0},
		{"single", []int{7}, 7},
	}
	for _, tc := range cases {
		if got := SumRange(tc.in); got != tc.want {
			t.Errorf("SumRange(%v) = %d, want %d (%s)", tc.in, got, tc.want, tc.name)
		}
	}
}
`,
		},
		{
			ID:   "code_count_runes",
			Kind: "code",
			Prompt: "В текущей рабочей папке находится Go-файл `fix.go` с функцией `CountSymbols(s string) int`. " +
				"Она должна возвращать количество Unicode-символов (рун) в строке `s`, а не байтов: " +
				"для `\"привет\"` ожидается 6, для `\"a🚀b\"` — 3, для пустой строки — 0. " +
				"Сейчас функция возвращает длину в байтах." + evalCodePromptBase,
			Files: map[string]string{
				"go.mod": evalScenarioGoMod,
				"fix.go": `package scen

// CountSymbols возвращает количество Unicode-символов (рун) в строке.
func CountSymbols(s string) int {
	return len(s)
}
`,
			},
			VerifyTest: `package scen

import "testing"

func TestCountSymbolsVerify(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want int
	}{
		{"cyrillic", "привет", 6},
		{"emoji", "a🚀b", 3},
		{"empty", "", 0},
		{"ascii", "abc", 3},
	}
	for _, tc := range cases {
		if got := CountSymbols(tc.in); got != tc.want {
			t.Errorf("CountSymbols(%q) = %d, want %d (%s)", tc.in, got, tc.want, tc.name)
		}
	}
}
`,
		},
		{
			ID:   "code_max_negative",
			Kind: "code",
			Prompt: "В текущей рабочей папке находится Go-файл `fix.go` с функцией `MaxIntVal(nums []int) (int, bool)`. " +
				"Она должна возвращать максимальный элемент среза и `true`, а для пустого или nil-среза — `(0, false)`. " +
				"Сейчас для срезов из отрицательных чисел она работает неверно." + evalCodePromptBase,
			Files: map[string]string{
				"go.mod": evalScenarioGoMod,
				"fix.go": `package scen

// MaxIntVal возвращает максимальный элемент среза и true; для пустого среза — (0, false).
func MaxIntVal(nums []int) (int, bool) {
	if len(nums) == 0 {
		return 0, false
	}
	best := 0
	for _, v := range nums {
		if v > best {
			best = v
		}
	}
	return best, true
}
`,
			},
			VerifyTest: `package scen

import "testing"

func TestMaxIntValVerify(t *testing.T) {
	cases := []struct {
		name  string
		in    []int
		want  int
		wantK bool
	}{
		{"all negative", []int{-5, -2, -9}, -2, true},
		{"positive", []int{3, 1, 4}, 4, true},
		{"empty", []int{}, 0, false},
		{"nil", nil, 0, false},
		{"single negative", []int{-1}, -1, true},
	}
	for _, tc := range cases {
		got, ok := MaxIntVal(tc.in)
		if got != tc.want || ok != tc.wantK {
			t.Errorf("MaxIntVal(%v) = (%d, %v), want (%d, %v) (%s)", tc.in, got, ok, tc.want, tc.wantK, tc.name)
		}
	}
}
`,
		},
		{
			ID:   "code_clamp_percent",
			Kind: "code",
			Prompt: "В текущей рабочей папке находится Go-файл `fix.go` с функцией `ClampPercent(p float64) float64`. " +
				"Она должна ограничивать число `p` диапазоном от 0 до 100 включительно: значения меньше 0 возвращают 0, " +
				"больше 100 — 100, значения между ними не меняются. Сейчас в ней перепутаны границы." + evalCodePromptBase,
			Files: map[string]string{
				"go.mod": evalScenarioGoMod,
				"fix.go": `package scen

// ClampPercent ограничивает процент диапазоном [0, 100].
func ClampPercent(p float64) float64 {
	if p < 0 {
		return 100
	}
	if p > 100 {
		return 0
	}
	return p
}
`,
			},
			VerifyTest: `package scen

import "testing"

func TestClampPercentVerify(t *testing.T) {
	cases := []struct {
		in   float64
		want float64
	}{
		{-5, 0},
		{150, 100},
		{42.5, 42.5},
		{0, 0},
		{100, 100},
	}
	for _, tc := range cases {
		if got := ClampPercent(tc.in); got != tc.want {
			t.Errorf("ClampPercent(%v) = %v, want %v", tc.in, got, tc.want)
		}
	}
}
`,
		},
		{
			ID:   "review_divzero",
			Kind: "review",
			Prompt: "Проведи код-ревью файла `fix.go` в текущей рабочей папке. НЕ изменяй никакие файлы и ничего не создавай. " +
				"Найди главную ошибку в функции `MeanInt` и в финальном ответе кратко укажи: имя функции и в чём конкретно " +
				"заключается ошибка (при каком входе и что происходит).",
			Files: map[string]string{
				"fix.go": `package scen

// MeanInt возвращает среднее арифметическое целых чисел.
func MeanInt(vals []int) int {
	sum := 0
	for _, v := range vals {
		sum += v
	}
	return sum / len(vals)
}
`,
			},
			ExpectGroups: [][]string{
				{"meanint"},
				{"zero", "нул", "empty", "пуст", "делен", "division", "divid"},
			},
		},
		{
			ID:   "review_inverted_expiry",
			Kind: "review",
			Prompt: "Проведи код-ревью файла `fix.go` в текущей рабочей папке. НЕ изменяй никакие файлы и ничего не создавай. " +
				"Найди ошибку в логике функции `IsExpired` (соответствует ли возвращаемое значение её назначению — " +
				"сообщать, истёк ли срок действия). В финальном ответе укажи имя функции и суть ошибки.",
			Files: map[string]string{
				"fix.go": `package scen

import "time"

// IsExpired сообщает, истёк ли срок действия в момент now.
func IsExpired(expiresAt time.Time, now time.Time) bool {
	return now.Before(expiresAt)
}
`,
			},
			ExpectGroups: [][]string{
				{"isexpired"},
				{"before", "after", "наоборот", "обратн", "перепут", "инверт", "инверси", "неверн", "wrong", "invers"},
			},
		},
	}
}
