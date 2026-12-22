package tools

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func TestRegistryRegisterAndDefinitions(t *testing.T) {
	r := NewRegistry()
	if err := r.Register(Tool{Name: "a", Description: "desc", Parameters: json.RawMessage(`{"type":"object"}`), Execute: func(context.Context, map[string]any, ToolContext) (string, error) { return "ok", nil }}); err != nil {
		t.Fatal(err)
	}
	if err := r.Register(Tool{Name: "a", Execute: func(context.Context, map[string]any, ToolContext) (string, error) { return "", nil }}); err == nil {
		t.Fatal("дубликат имени должен быть ошибкой")
	}
	if err := r.Register(Tool{Name: " ", Execute: func(context.Context, map[string]any, ToolContext) (string, error) { return "", nil }}); err == nil {
		t.Fatal("пустое имя должно быть ошибкой")
	}
	if err := r.Register(Tool{Name: "no-exec"}); err == nil {
		t.Fatal("без Execute должно быть ошибкой")
	}
	if err := r.Register(Tool{Name: "b", Execute: func(context.Context, map[string]any, ToolContext) (string, error) { return "", nil }}); err != nil {
		t.Fatal(err)
	}
	list := r.List()
	if len(list) != 2 || list[0].Name != "a" || list[1].Name != "b" {
		t.Fatalf("List = %+v", list)
	}
	defs := r.Definitions()
	if len(defs) != 2 || defs[0].Function.Name != "a" || defs[0].Type != "function" {
		t.Fatalf("defs = %+v", defs)
	}
	if string(defs[1].Function.Parameters) != `{"type":"object","properties":{}}` {
		t.Fatalf("параметры по умолчанию = %s", defs[1].Function.Parameters)
	}
}

func TestRegistryExecuteErrorsAndPanic(t *testing.T) {
	r := NewRegistry()
	_ = r.Register(Tool{Name: "err", Execute: func(context.Context, map[string]any, ToolContext) (string, error) {
		return "", errors.New("сломалось")
	}})
	_ = r.Register(Tool{Name: "panic", Execute: func(context.Context, map[string]any, ToolContext) (string, error) {
		panic("boom")
	}})
	_ = r.Register(Tool{Name: "ok", Execute: func(_ context.Context, args map[string]any, tctx ToolContext) (string, error) {
		return tctx.RootDir + ":" + args["x"].(string), nil
	}})

	if got := r.Execute(context.Background(), "missing", nil, ToolContext{}); !strings.HasPrefix(got, "Error: неизвестный инструмент") {
		t.Fatalf("unknown = %q", got)
	}
	if got := r.Execute(context.Background(), "err", nil, ToolContext{}); got != "Error: сломалось" {
		t.Fatalf("err = %q", got)
	}
	if got := r.Execute(context.Background(), "panic", nil, ToolContext{}); !strings.Contains(got, "panic") || !strings.Contains(got, "boom") {
		t.Fatalf("panic = %q", got)
	}
	if got := r.Execute(context.Background(), "ok", map[string]any{"x": "1"}, ToolContext{RootDir: "/r"}); got != "/r:1" {
		t.Fatalf("ok = %q", got)
	}
}

func TestArgHelpers(t *testing.T) {
	args := map[string]any{"s": "text", "n": 3.5, "list": []any{"a", 1, "b"}}
	if s, ok := StringArg(args, "s"); !ok || s != "text" {
		t.Errorf("StringArg = %q, %v", s, ok)
	}
	if _, ok := StringArg(args, "n"); ok {
		t.Error("StringArg должен вернуть false для не-строки")
	}
	if n, ok := IntArg(args, "n"); !ok || n != 3 {
		t.Errorf("IntArg = %d, %v", n, ok)
	}
	if list := StringSliceArg(args, "list"); len(list) != 2 || list[0] != "a" || list[1] != "b" {
		t.Errorf("StringSliceArg = %v", list)
	}
}
