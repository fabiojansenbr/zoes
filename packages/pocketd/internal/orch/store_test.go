package orch

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"pocketd/internal/proto"
	"pocketd/internal/sqlmigrate"
)

func TestPruneDropsEventsOlderThanADayButKeepsEachSessionsNewest(t *testing.T) {
	s := openTest(t)
	now := time.Now()
	ms := now.UnixMilli()
	hour := int64(time.Hour / time.Millisecond)
	execAll(t, s,
		`INSERT INTO events (session_id, kind, payload, at) VALUES ('a', 'x', '{}', `+itoa(ms-26*hour)+`)`,
		`INSERT INTO events (session_id, kind, payload, at) VALUES ('a', 'x', '{}', `+itoa(ms-25*hour)+`)`,
		`INSERT INTO events (session_id, kind, payload, at) VALUES ('a', 'x', '{}', `+itoa(ms-23*hour)+`)`,
		`INSERT INTO events (session_id, kind, payload, at) VALUES ('b', 'x', '{}', `+itoa(ms-30*hour)+`)`,
	)
	if err := s.Prune(now); err != nil {
		t.Fatal(err)
	}
	if n := countRows(s, `SELECT COUNT(*) FROM events WHERE session_id = 'a'`); n != 1 {
		t.Errorf("events of a = %d, want only the one under a day old", n)
	}
	if n := countRows(s, `SELECT COUNT(*) FROM events WHERE session_id = 'b'`); n != 1 {
		t.Errorf("events of b = %d, want its newest kept", n)
	}
}

func TestPruneDropsReceiptsOlderThanAWeek(t *testing.T) {
	s := openTest(t)
	now := time.Now()
	ms := now.UnixMilli()
	day := int64(24 * time.Hour / time.Millisecond)
	execAll(t, s,
		`INSERT INTO receipts (command_id, spec_hash, result, at) VALUES ('old', 'h', '{}', `+itoa(ms-7*day-1000)+`)`,
		`INSERT INTO receipts (command_id, spec_hash, result, at) VALUES ('new', 'h', '{}', `+itoa(ms-7*day+60000)+`)`,
	)
	if err := s.Prune(now); err != nil {
		t.Fatal(err)
	}
	if n := countRows(s, `SELECT COUNT(*) FROM receipts WHERE command_id = 'new'`); n != 1 {
		t.Errorf("a receipt just under a week old was dropped")
	}
	if n := countRows(s, `SELECT COUNT(*) FROM receipts WHERE command_id = 'old'`); n != 0 {
		t.Errorf("a receipt just over a week old was kept")
	}
}

func TestPruneDropsWhatAClosedSessionOwnsFifteenDaysAfterItClosed(t *testing.T) {
	day := int64(24 * time.Hour / time.Millisecond)
	for _, c := range []struct{ table, owner, insert string }{
		{"turns", "session_id", `INSERT INTO turns (session_id, state, started_at) VALUES ('%[1]s', 'completed', 1)`},
		{"queue", "session_id", `INSERT INTO queue (id, session_id, text, ord, created_at) VALUES ('q%[1]s', '%[1]s', 'hi', 1, 1)`},
		{"requests", "session_id", `INSERT INTO requests (id, session_id, kind, payload, created_at) VALUES ('r%[1]s', '%[1]s', 'question', '{}', 1)`},
		{"delegations", "parent_id", `INSERT INTO delegations (task_id, parent_id, child_id, created_at) VALUES ('t%[1]s', '%[1]s', 'other', 1)`},
		{"transfers", "source_id", `INSERT INTO transfers (id, source_id, target_id, kind, state, created_at) VALUES ('x%[1]s', '%[1]s', 'other', 'fork', 'done', 1)`},
		{"tokens", "session_id", `INSERT INTO tokens (hash, session_id, agent, issued_at, last_alive) VALUES ('h%[1]s', '%[1]s', 'claude', 1, 1)`},
		{"held", "session_id", `INSERT INTO held (session_id, task_id, until_at) VALUES ('%[1]s', 'task', 1)`},
	} {
		t.Run(c.table, func(t *testing.T) {
			s := openTest(t)
			now := time.Now()
			ms := now.UnixMilli()
			execAll(t, s,
				`INSERT INTO sessions (id, closed_at) VALUES ('gone', `+itoa(ms-16*day)+`)`,
				`INSERT INTO sessions (id, closed_at) VALUES ('kept', `+itoa(ms-14*day)+`)`,
				`INSERT INTO sessions (id, closed_at) VALUES ('open', 0)`,
				fmt.Sprintf(c.insert, "gone"), fmt.Sprintf(c.insert, "kept"), fmt.Sprintf(c.insert, "open"),
			)
			if err := s.Prune(now); err != nil {
				t.Fatal(err)
			}
			if n := countRows(s, `SELECT COUNT(*) FROM `+c.table); n != 2 {
				t.Errorf("%s rows = %d, want the two of the sessions closed under 15 days ago or open", c.table, n)
			}
			if n := countRows(s, `SELECT COUNT(*) FROM `+c.table+` WHERE `+c.owner+` = 'gone'`); n != 0 {
				t.Errorf("%s rows of a session closed 16 days ago = %d", c.table, n)
			}
		})
	}
}

func TestPruneKeepsAClosedChatABotHadAsItsHome(t *testing.T) {
	s := openTest(t)
	now := time.Now()
	execAll(t, s,
		`INSERT INTO sessions (id, bot_id, closed_at) VALUES ('home', 'bot_a', `+itoa(now.Add(-ClosedKept-time.Hour).UnixMilli())+`)`,
		`INSERT INTO items (session_id, item_id, seq, epoch, kind, body, ts) VALUES ('home', 'i1', 1, 1, 'user', '{}', 1)`,
	)
	if err := s.Prune(now); err != nil {
		t.Fatal(err)
	}
	if n := countRows(s, `SELECT COUNT(*) FROM items WHERE session_id = 'home'`); n != 1 {
		t.Fatal("a chat a bot had as its Home was dropped")
	}
}

func execAll(t *testing.T, s *Store, stmts ...string) {
	t.Helper()
	if err := s.Tx(func(tx *Tx) error {
		for _, q := range stmts {
			if _, err := tx.Exec(q); err != nil {
				return fmt.Errorf("%s: %w", q, err)
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func countRows(s *Store, q string) int {
	var n int
	s.db.QueryRow(q).Scan(&n)
	return n
}

func seedItems(t *testing.T, s *Store, n int) {
	t.Helper()
	execAll(t, s,
		`WITH RECURSIVE k(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM k WHERE i < `+itoa(int64(n))+`)
		INSERT INTO items (session_id, item_id, seq, epoch, kind, text, body, ts) SELECT 's' || (i % 80), 'i' || i, i, 1, 'assistant', 'words about the code ' || i, zeroblob(3000), i FROM k`,
		`INSERT INTO items_fts (rowid, session_id, item_id, text) SELECT rowid, session_id, item_id, text FROM items`,
	)
}

func writeItems(s *Store) time.Duration {
	k := NewSink(s)
	defer k.Close()
	start := time.Now()
	for i := range 200 {
		k.Item("live", 1, proto.Item{ID: fmt.Sprintf("n%d", i%20), Seq: int64(i), Kind: "assistant", Text: fmt.Sprintf("streaming %d", i)})
	}
	k.Flush()
	return time.Since(start)
}

func TestAnItemWriteCostsNoMoreInABigStore(t *testing.T) {
	small := writeItems(openTest(t))
	s := openTest(t)
	seedItems(t, s, 20000)
	if big := writeItems(s); big > 4*small+100*time.Millisecond {
		t.Fatalf("200 item writes took %v beside 20000 items, %v in an empty store", big, small)
	}
}

func TestAStoreFromBeforeFindsARewrittenItemOnce(t *testing.T) {
	s := openTest(t)
	execAll(t, s,
		`DROP TABLE items_fts`,
		`CREATE VIRTUAL TABLE items_fts USING fts5 (session_id UNINDEXED, item_id UNINDEXED, text)`,
		`DELETE FROM schema_version WHERE version > 5`,
		`ALTER TABLE sessions DROP COLUMN recap`,
		`ALTER TABLE delegations DROP COLUMN bot`,
		`ALTER TABLE delegations DROP COLUMN bot_id`,
		`ALTER TABLE delegations DROP COLUMN depth`,
		`ALTER TABLE delegations DROP COLUMN pr_repo`,
		`ALTER TABLE delegations DROP COLUMN pr_number`,
		`DROP INDEX sessions_bot`,
		`ALTER TABLE sessions DROP COLUMN bot_id`,
		`ALTER TABLE delegations DROP COLUMN machine_name`,
		`ALTER TABLE delegations DROP COLUMN placed_auto`,
		`ALTER TABLE delegations DROP COLUMN result_branch`,
		`ALTER TABLE delegations DROP COLUMN awaits_start`,
		`ALTER TABLE delegations DROP COLUMN additions`,
		`ALTER TABLE delegations DROP COLUMN deletions`,
		`ALTER TABLE delegations DROP COLUMN files`,
		`DROP INDEX delegations_goal`,
		`ALTER TABLE delegations DROP COLUMN goal_id`,
		`ALTER TABLE requests DROP COLUMN closed_at`,
		`ALTER TABLE requests DROP COLUMN outcome`,
		`ALTER TABLE requests DROP COLUMN choice`,
		`ALTER TABLE delegations DROP COLUMN requires_os`,
		`ALTER TABLE delegations DROP COLUMN stepped_down_by_machine`,
		`ALTER TABLE queue DROP COLUMN sender`,
		`DROP TABLE task_comments`,
		`DROP TABLE goals`,
		`DROP TABLE checkpoints`,
		`DROP TRIGGER bot_library_gone`,
		`DROP TABLE bot_library`,
		`ALTER TABLE sessions DROP COLUMN library`,
		`INSERT INTO items (session_id, item_id, seq, epoch, kind, text, body, ts) VALUES ('a', 'i1', 1, 1, 'user', 'first draft', '{}', 1), ('a', 'i2', 2, 1, 'user', 'other words', '{}', 2)`,
		`INSERT INTO items_fts (rowid, session_id, item_id, text) VALUES (2, 'a', 'i1', 'first draft'), (1, 'a', 'i2', 'other words')`,
	)
	if err := sqlmigrate.Run(s.db, migrations); err != nil {
		t.Fatal(err)
	}
	k := NewSink(s)
	k.Item("a", 1, proto.Item{ID: "i1", Seq: 1, Kind: "user", Text: "second draft"})
	k.Close()
	for q, want := range map[string]int{"first": 0, "second": 1, "draft": 1, "other": 1} {
		if n := countRows(s, `SELECT COUNT(*) FROM items_fts WHERE items_fts MATCH '`+q+`'`); n != want {
			t.Errorf("%q finds %d, want %d", q, n, want)
		}
	}
}

func TestPruneDropsTheSearchRowsOfASessionItDrops(t *testing.T) {
	s := openTest(t)
	day := int64(24 * time.Hour / time.Millisecond)
	k := NewSink(s)
	k.Item("gone", 1, proto.Item{ID: "i1", Seq: 1, Kind: "user", Text: "gone words"})
	k.Item("kept", 1, proto.Item{ID: "i1", Seq: 1, Kind: "user", Text: "kept words"})
	k.Close()
	execAll(t, s, `UPDATE sessions SET closed_at = `+itoa(time.Now().UnixMilli()-16*day)+` WHERE id = 'gone'`)
	if err := s.Prune(time.Now()); err != nil {
		t.Fatal(err)
	}
	if n := countRows(s, `SELECT COUNT(*) FROM items_fts WHERE items_fts MATCH 'words'`); n != 1 {
		t.Fatalf("search rows = %d, want only the kept session's", n)
	}
}

func TestTheWALShrinksBackAfterABigWrite(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	execAll(t, s, `WITH RECURSIVE k(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM k WHERE i < 12000)
		INSERT INTO items (session_id, item_id, seq, epoch, kind, body, ts) SELECT 'a', 'i' || i, i, 1, 'assistant', randomblob(3000), i FROM k`)
	execAll(t, s, `INSERT INTO items (session_id, item_id, seq, epoch, kind, body, ts) VALUES ('a', 'last', 0, 1, 'user', '{}', 0)`)
	st, err := os.Stat(filepath.Join(dir, "state", "orchestrator.db-wal"))
	if err != nil {
		t.Fatal(err)
	}
	if st.Size() > walKept {
		t.Fatalf("WAL is %d bytes after the write that followed a big one", st.Size())
	}
}

func TestAStoreFromBeforeKeepsTheNewestSearchRowOfAnItemWrittenTwice(t *testing.T) {
	s := openTest(t)
	execAll(t, s,
		`DROP TABLE items_fts`,
		`CREATE VIRTUAL TABLE items_fts USING fts5 (session_id UNINDEXED, item_id UNINDEXED, text)`,
		`DELETE FROM schema_version WHERE version > 5`,
		`ALTER TABLE sessions DROP COLUMN recap`,
		`ALTER TABLE delegations DROP COLUMN bot`,
		`ALTER TABLE delegations DROP COLUMN bot_id`,
		`ALTER TABLE delegations DROP COLUMN depth`,
		`ALTER TABLE delegations DROP COLUMN pr_repo`,
		`ALTER TABLE delegations DROP COLUMN pr_number`,
		`DROP INDEX sessions_bot`,
		`ALTER TABLE sessions DROP COLUMN bot_id`,
		`ALTER TABLE delegations DROP COLUMN machine_name`,
		`ALTER TABLE delegations DROP COLUMN placed_auto`,
		`ALTER TABLE delegations DROP COLUMN result_branch`,
		`ALTER TABLE delegations DROP COLUMN awaits_start`,
		`ALTER TABLE delegations DROP COLUMN additions`,
		`ALTER TABLE delegations DROP COLUMN deletions`,
		`ALTER TABLE delegations DROP COLUMN files`,
		`DROP INDEX delegations_goal`,
		`ALTER TABLE delegations DROP COLUMN goal_id`,
		`ALTER TABLE requests DROP COLUMN closed_at`,
		`ALTER TABLE requests DROP COLUMN outcome`,
		`ALTER TABLE requests DROP COLUMN choice`,
		`ALTER TABLE delegations DROP COLUMN requires_os`,
		`ALTER TABLE delegations DROP COLUMN stepped_down_by_machine`,
		`ALTER TABLE queue DROP COLUMN sender`,
		`DROP TABLE task_comments`,
		`DROP TABLE goals`,
		`DROP TABLE checkpoints`,
		`DROP TRIGGER bot_library_gone`,
		`DROP TABLE bot_library`,
		`ALTER TABLE sessions DROP COLUMN library`,
		`INSERT INTO items (session_id, item_id, seq, epoch, kind, text, body, ts) VALUES ('a', 'i1', 1, 1, 'user', 'newer', '{}', 1)`,
		`INSERT INTO items_fts (rowid, session_id, item_id, text) VALUES (1, 'a', 'i1', 'older'), (2, 'a', 'i1', 'newer')`,
	)
	if err := sqlmigrate.Run(s.db, migrations); err != nil {
		t.Fatal(err)
	}
	if n := countRows(s, `SELECT COUNT(*) FROM items_fts WHERE items_fts MATCH 'newer'`); n != 1 {
		t.Fatalf("newer finds %d", n)
	}
}

func TestUpgradingEndsTheWorkBotsLeftWaitingAndLeavesOtherWorkAlone(t *testing.T) {
	s := openTest(t)
	execAll(t, s,
		`DELETE FROM schema_version WHERE version > 21`,
		`ALTER TABLE delegations DROP COLUMN stepped_down_by_machine`,
		`INSERT INTO delegations (task_id, parent_id, child_id, isolation, status, awaits_start, created_at) VALUES
			('start', 'home', '', 'worktree', 'queued', 1, 1), ('handoff', 'home', 'chat', 'home', 'working', 0, 1),
			('slot', 'own', '', 'worktree', 'queued', 0, 1), ('done', 'home', 'chat', 'home', 'completed', 0, 1),
			('worked', 'own', 'worker', 'worktree', 'completed', 0, 1)`,
		`INSERT INTO queue (id, session_id, text, origin, ord, state, created_at) VALUES
			('q1', 'home', 'x', 'handoff', 1, 'pending', 1), ('q2', 'home', 'x', 'ticket', 2, 'held', 1), ('q3', 'own', 'x', 'wake', 1, 'pending', 1)`,
		`INSERT INTO queue (id, session_id, text, origin, ord, state, refs, sender, created_at) VALUES
			('q4', 'home', 'x', 'wake', 3, 'held', '["t1","paused"]', 'worker', 1), ('q5', 'home', 'x', 'user', 4, 'held', '["paused"]', '', 1),
			('q6', 'own', 'x', 'user', 2, 'held', '["cut"]', 'other', 1), ('q7', 'own', 'x', 'wake', 3, 'held', '', 'other', 1)`,
		`INSERT INTO outbox (session_id, kind, payload, created_at) VALUES ('home', 'handoff.home', '{}', 1), ('own', 'turn.start', '{}', 1)`,
		`INSERT INTO outbox (session_id, kind, payload, state, created_at) VALUES ('home', 'turn.start', '{"origin":"handoff"}', 'pending', 1),
			('home', 'turn.start', '{"origin":"ticket"}', 'running', 1), ('own', 'turn.start', '{"origin":"wake"}', 'running', 1)`,
	)
	if err := sqlmigrate.Run(s.db, migrations); err != nil {
		t.Fatal(err)
	}
	for q, want := range map[string]int{
		`SELECT COUNT(*) FROM delegations WHERE task_id IN ('start', 'handoff') AND status = 'cancelled' AND delivery = 'disposed' AND settled_at > 0`: 2,
		`SELECT COUNT(*) FROM delegations WHERE task_id = 'slot' AND status = 'queued' AND delivery = 'none'`:                                          1,
		`SELECT COUNT(*) FROM delegations WHERE task_id = 'done' AND status = 'completed' AND settled_at = 0`:                                          1,
		`SELECT COUNT(*) FROM delegations WHERE child_id = 'chat'`:                                                                                     0,
		`SELECT COUNT(*) FROM delegations WHERE task_id = 'worked' AND child_id = 'worker'`:                                                            1,
		`SELECT COUNT(*) FROM queue WHERE id IN ('q1', 'q2', 'q4') AND state = 'cancelled'`:                                                            3,
		`SELECT COUNT(*) FROM queue WHERE id IN ('q5', 'q6', 'q7') AND state = 'held'`:                                                                 3,
		`SELECT COUNT(*) FROM queue WHERE id = 'q3' AND state = 'pending'`:                                                                             1,
		`SELECT COUNT(*) FROM outbox WHERE kind = 'handoff.home' AND state = 'failed'`:                                                                 1,
		`SELECT COUNT(*) FROM outbox WHERE session_id = 'home' AND kind = 'turn.start' AND state = 'failed'`:                                           2,
		`SELECT COUNT(*) FROM outbox WHERE session_id = 'own' AND kind = 'turn.start' AND state IN ('pending', 'running')`:                             2,
	} {
		if n := countRows(s, q); n != want {
			t.Errorf("%s = %d, want %d", q, n, want)
		}
	}
}

func TestWhatASessionAskedForAndNotStartedIsCancelledAndNeverLaunched(t *testing.T) {
	s := openTest(t)
	launch := `('launch:%[1]s', '` + EffLaunch + `', '{"taskId":"%[1]s","parent":"%[2]s"}', '` + CmdDelegateStarted + `', '` + CmdDelegateFailed + `', 1)`
	execAll(t, s,
		`INSERT INTO delegations (task_id, parent_id, child_id, agent, brief, access, status, created_at) VALUES
			('waits', 'home', '', 'claude', 'ship it', 'auto', 'queued', 1), ('starts', 'home', '', 'claude', 'ship it', 'auto', 'starting', 1),
			('runs', 'home', 'worker', 'claude', 'ship it', 'auto', 'working', 1), ('mine', 'own', '', 'claude', 'ship it', 'auto', 'starting', 1)`,
		`INSERT INTO outbox (session_id, kind, payload, then_cmd, else_cmd, created_at) VALUES `+fmt.Sprintf(launch, "starts", "home")+`, `+fmt.Sprintf(launch, "mine", "own"),
	)
	for _, id := range []string{"home", "own"} {
		putSession(t, s, Session{ID: id, Agent: "claude", Access: "auto", Status: "working", Project: "proj", Cwd: "/r"})
	}

	if err := s.CancelUnstarted([]string{"home"}, time.Now()); err != nil {
		t.Fatal(err)
	}

	if n := countRows(s, `SELECT COUNT(*) FROM delegations WHERE task_id = 'runs' AND status = 'working'`); n != 1 {
		t.Fatal("the task that had started was cancelled too")
	}
	f := &fakeEffector{result: func(Effect) (map[string]any, error) { return map[string]any{"childId": "kid"}, nil }}
	e := NewEngine(s, f)
	e.Agent = agents
	if err := e.Recover(); err != nil {
		t.Fatal(err)
	}
	if _, err := e.Dispatch(Command{Kind: CmdDelegatePump, Session: "home"}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool {
		return countRows(s, `SELECT COUNT(*) FROM delegations WHERE task_id = 'mine' AND status = 'working' AND child_id = 'kid'`) == 1
	})
	if ran := f.kinds(); slices.Contains(ran, EffLaunch+"@launch:waits") || slices.Contains(ran, EffLaunch+"@launch:starts") {
		t.Fatalf("a cancelled task was launched: %v", ran)
	}
	if n := countRows(s, `SELECT COUNT(*) FROM delegations WHERE task_id IN ('waits', 'starts') AND status = 'cancelled' AND delivery = 'disposed' AND settled_at > 0`); n != 2 {
		t.Fatalf("%d of the 2 tasks that had not started ended cancelled", n)
	}
}

func TestUpgradingKeepsWhatItsOwnerTellsAHomeChatOutOfTheHandOffItAnswered(t *testing.T) {
	s := openTest(t)
	execAll(t, s,
		`DELETE FROM schema_version WHERE version > 21`,
		`ALTER TABLE delegations DROP COLUMN stepped_down_by_machine`,
		`INSERT INTO delegations (task_id, parent_id, child_id, isolation, status, summary, created_at) VALUES ('handed', 'p', 'chat', 'home', 'completed', 'Shipped', 1)`,
	)
	if err := sqlmigrate.Run(s.db, migrations); err != nil {
		t.Fatal(err)
	}
	putSession(t, s, Session{ID: "p", Agent: "claude", Access: "auto", Status: "idle", Project: "proj", Cwd: "/r"})
	putSession(t, s, Session{ID: "chat", Agent: "claude", Access: "ask", Status: "idle", Project: "proj", Cwd: "/r"})
	e := NewEngine(s, &fakeEffector{result: func(e Effect) (map[string]any, error) {
		if e.Kind == EffTurnStart {
			return started()
		}
		return nil, nil
	}})
	e.Agent = agents
	k := NewSink(s)
	defer k.Close()
	k.OnTurn = e.OnTurn
	if _, err := e.Dispatch(NewCommand("m1", CmdMessageSend, "chat", SendPayload{Text: "Only for this chat"})); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool {
		return countRows(s, `SELECT COUNT(*) FROM outbox WHERE session_id = 'chat' AND kind = '`+EffTurnStart+`' AND state = 'done'`) == 1
	})
	k.Summary(proto.AgentSummary{ID: "chat", Provider: "claude", Status: "working"})
	k.Item("chat", 1, proto.Item{ID: "i1", Seq: 1, Kind: "assistant", Text: "A reply for its owner"})
	k.Item("chat", 1, proto.Item{ID: "i2", Seq: 2, Kind: "result", OK: true})
	k.Summary(proto.AgentSummary{ID: "chat", Provider: "claude", Status: "done"})
	k.Flush()
	time.Sleep(150 * time.Millisecond)
	if ts, _ := s.Delegations(`parent_id = 'p'`); len(ts) != 1 || ts[0].Summary != "Shipped" {
		t.Fatalf("what the chat was told reached the session that once handed it work: %+v", ts)
	}
}

func TestATimelineLeavesOutTheKindsOlderVersionsStored(t *testing.T) {
	s := openTest(t)
	insert := `INSERT INTO items (session_id, item_id, seq, epoch, kind, body, ts) VALUES ('s', '%[1]s', %[2]d, 1, '%[1]s', '{"kind":"%[1]s","id":"%[1]s"}', 1)`
	for i, kind := range []string{"user", "ask", "connector_request", "file", "handoff", "report", "assistant"} {
		execAll(t, s, fmt.Sprintf(insert, kind, i+1))
	}
	items, err := s.Items("s")
	if err != nil || len(items) != 2 || items[0].Kind != "user" || items[1].Kind != "assistant" {
		t.Fatalf("%+v, %v", items, err)
	}
	if _, err := json.Marshal(items); err != nil {
		t.Fatal(err)
	}
}
