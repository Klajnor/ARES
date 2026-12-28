package agent

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ares/internal/config"
	"ares/internal/llm"
	"ares/internal/security"
	"ares/internal/snapshots"
	"ares/internal/storage"
	"ares/internal/tools"
)

func newDiffTestSystem(t *testing.T, rootDir, dataDir string, scripts map[RoleName][]fakeStep) (*AgentSystem, *storage.Store, config.Config, *[]AgentEvent) {
	t.Helper()
	// go.mod делает rootDir репозиторием: upgradeRootDir не подменит его реальным src АРЭС.
	if err := os.WriteFile(filepath.Join(rootDir, "go.mod"), []byte("module ares\n\ngo 1.27\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	envMap := map[string]string{
		"AI_API_KEY":     "sk-test",
		"ARES_DATA_DIR":  dataDir,
		"ARES_LANG":      "en",
		"ARES_MAX_STEPS": "10",
	}
	cfg := config.LoadConfig(envMap, rootDir)
	ctx := tools.ToolContext{
		RootDir: rootDir, WorkspaceDir: rootDir, WorkspaceDirs: []string{rootDir},
		DataDir: cfg.DataDir, KnowledgeDir: cfg.KnowledgeDir,
	}
	store := storage.New(cfg.DataDir)
	events := &[]AgentEvent{}
	log := &[]recordedCall{}
	system, err := NewAgentSystem(AgentSystemOptions{
		Config: &cfg, Ctx: ctx, Storage: store, Tools: allTools(), Env: envMap,
		LLMFactory: scriptedFactory(scripts, log),
		OnEvent:    func(e AgentEvent) { *events = append(*events, e) },
	})
	if err != nil {
		t.Fatalf("NewAgentSystem: %v", err)
	}
	return system, store, cfg, events
}

func TestRunFileDiffEventSnapshotAndNoModelHistory(t *testing.T) {
	rootDir := t.TempDir()
	dataDir := t.TempDir()
	const secret = "sekret-xyz-123"
	security.RegisterSecret(secret)
	scripts := map[RoleName][]fakeStep{
		RoleWorker: {
			{Calls: []fakeCall{{Name: "self_write", Args: map[string]any{
				"path": "diff.txt", "content": "alpha\n" + secret + "\nbeta\n",
			}}}},
			{Text: "done"},
		},
	}
	system, store, cfg, events := newDiffTestSystem(t, rootDir, dataDir, scripts)
	sess, err := store.CreateSession("diff turn", "worker", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := store.AddMessage(sess.ID, llm.Message{Role: "user", Content: "earlier question"}); err != nil {
		t.Fatal(err)
	}
	before, _ := store.GetSession(sess.ID)
	baseLeaf := before.LeafID
	if baseLeaf == "" {
		t.Fatal("base leaf empty")
	}
	out, err := system.Run(context.Background(), RoleWorker, "write diff file", RunOptions{SessionID: sess.ID})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if out == nil || out.Text != "done" {
		t.Fatalf("outcome = %+v", out)
	}
	// 1) Событие file_diff есть, имя/текст очищены Redact, секрет не утёк.
	var diffEv *AgentEvent
	for i := range *events {
		if (*events)[i].Type == EventFileDiff {
			diffEv = &(*events)[i]
		}
	}
	if diffEv == nil {
		t.Fatalf("no EventFileDiff in events: %+v", *events)
	}
	if diffEv.Role != RoleWorker || diffEv.Name != "diff.txt" || !diffEv.OK {
		t.Errorf("EventFileDiff meta = %+v", diffEv)
	}
	if !strings.Contains(diffEv.Result, "+alpha") || !strings.Contains(diffEv.Result, "+beta") {
		t.Errorf("file diff body missing lines: %q", diffEv.Result)
	}
	if strings.Contains(diffEv.Result, secret) {
		t.Errorf("EventFileDiff leaks registered secret: %q", diffEv.Result)
	}
	// 2) Diff НЕ попал в сообщения модели: модель видит только прежний краткий результат.
	msgs, err := store.GetMessages(sess.ID)
	if err != nil {
		t.Fatal(err)
	}
	sawWriteResult := false
	for _, m := range msgs {
		if strings.Contains(m.Content, "+alpha") || strings.Contains(m.Content, "+beta") || strings.Contains(m.Content, secret) {
			t.Errorf("model history contains diff/secret content: role=%s content=%q", m.Role, m.Content)
		}
		if m.Role == "tool" && strings.Contains(m.Content, "Записано: diff.txt") {
			sawWriteResult = true
		}
	}
	if !sawWriteResult {
		t.Errorf("tool result for model missing in messages: %+v", msgs)
	}
	// 3) Снапшот хода: один чекпоинт с BaseLeafID до user-сообщения хода; новый файл Existed=false.
	list, err := snapshots.GetStore(cfg.DataDir).List(sess.ID)
	if err != nil || len(list) != 1 {
		t.Fatalf("checkpoints = %+v, %v", list, err)
	}
	if list[0].BaseLeafID != baseLeaf || len(list[0].Files) != 1 {
		t.Fatalf("checkpoint meta = %+v, want BaseLeafID %q and 1 file", list[0], baseLeaf)
	}
	if fm := list[0].Files[0]; fm.Existed || fm.Rel != "diff.txt" {
		t.Errorf("FileMeta = %+v, want Existed=false Rel=diff.txt", fm)
	}
}

func TestRunDelegateSharesTurnSnapshotGroup(t *testing.T) {
	rootDir := t.TempDir()
	dataDir := t.TempDir()
	scripts := map[RoleName][]fakeStep{
		RoleOrchestratorSmart: {
			delegateCall("worker", "write child file", "child write"),
			delegateCall("worker-very-smart", "write smart file", "smart write"),
			{Text: "parent final"},
		},
		RoleWorker: {
			{Calls: []fakeCall{{Name: "self_write", Args: map[string]any{"path": "child.txt", "content": "child\n"}}}},
			{Text: "child done"},
		},
		RoleWorkerVerySmart: {
			{Calls: []fakeCall{{Name: "self_write", Args: map[string]any{"path": "smart.txt", "content": "smart\n"}}}},
			{Text: "smart done"},
		},
	}
	system, store, cfg, events := newDiffTestSystem(t, rootDir, dataDir, scripts)
	sess, err := store.CreateSession("delegate turn", "orchestrator_smart", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := store.AddMessage(sess.ID, llm.Message{Role: "user", Content: "earlier"}); err != nil {
		t.Fatal(err)
	}
	before, _ := store.GetSession(sess.ID)
	baseLeaf := before.LeafID
	if _, err := system.Run(context.Background(), RoleOrchestratorSmart, "delegate write", RunOptions{SessionID: sess.ID}); err != nil {
		t.Fatalf("Run: %v", err)
	}
	list, err := snapshots.GetStore(cfg.DataDir).List(sess.ID)
	if err != nil || len(list) != 1 {
		t.Fatalf("root session checkpoints = %+v, %v (delegate files must share root checkpoint)", list, err)
	}
	if list[0].BaseLeafID != baseLeaf {
		t.Errorf("BaseLeafID = %q, want %q", list[0].BaseLeafID, baseLeaf)
	}
	rels := map[string]bool{}
	for _, fm := range list[0].Files {
		rels[fm.Rel] = true
	}
	if !rels["child.txt"] || !rels["smart.txt"] {
		t.Errorf("checkpoint files = %v, want child.txt and smart.txt in one root checkpoint", rels)
	}
	// События diff субагентов тоже пришли в родительский OnEvent.
	diffRoles := map[RoleName]bool{}
	var childSIDs []string
	for _, ev := range *events {
		if ev.Type == EventSubagentStart {
			childSIDs = append(childSIDs, ev.SessionID)
		}
		if ev.Type == EventFileDiff {
			diffRoles[ev.Role] = true
		}
	}
	if !diffRoles[RoleWorker] || !diffRoles[RoleWorkerVerySmart] {
		t.Errorf("missing subagent EventFileDiff roles: %v (events=%+v)", diffRoles, *events)
	}
	if len(childSIDs) < 2 {
		t.Fatalf("expected 2 delegated child sessions, got %v", childSIDs)
	}
	for _, childSID := range childSIDs {
		if childList, err := snapshots.GetStore(cfg.DataDir).List(childSID); err != nil || len(childList) != 0 {
			t.Errorf("child session %s must not have its own checkpoint: %+v, %v", childSID, childList, err)
		}
	}
}

func TestRunEphemeralCreatesNoSnapshots(t *testing.T) {
	rootDir := t.TempDir()
	dataDir := t.TempDir()
	scripts := map[RoleName][]fakeStep{
		RoleWorker: {
			{Calls: []fakeCall{{Name: "self_write", Args: map[string]any{"path": "eph.txt", "content": "eph\n"}}}},
			{Text: "done"},
		},
	}
	system, _, cfg, _ := newDiffTestSystem(t, rootDir, dataDir, scripts)
	if _, err := system.Run(context.Background(), RoleWorker, "ephemeral write", RunOptions{Ephemeral: true}); err != nil {
		t.Fatalf("ephemeral Run: %v", err)
	}
	if _, err := os.Stat(filepath.Join(cfg.DataDir, "snapshots")); !os.IsNotExist(err) {
		t.Errorf("ephemeral run must not create snapshots dir: %v", err)
	}
	if _, err := os.Stat(filepath.Join(rootDir, "eph.txt")); err != nil {
		t.Errorf("ephemeral self_write should still write the file: %v", err)
	}
}
