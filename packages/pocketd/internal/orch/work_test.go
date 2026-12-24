package orch

import (
	"fmt"
	"strings"
	"testing"

	"pocketd/internal/proto"
)

// worked is a store whose task ran in kid from 10 to 20, where kid's items are items.
func worked(t *testing.T, status string, items ...proto.Item) (*Store, Delegation) {
	t.Helper()
	s := openTest(t)
	putSession(t, s, Session{ID: "kid", Agent: "claude", Status: "done"})
	k := NewSink(s)
	for i, it := range items {
		it.ID, it.Seq = fmt.Sprint("i", i), int64(i+1)
		k.Item("kid", 1, it)
	}
	k.Close()
	return s, Delegation{TaskID: "t", ChildID: "kid", Status: status, CreatedAt: 10, SettledAt: 20}
}

func texts(steps []proto.WorkStep) string {
	var out []string
	for _, s := range steps {
		out = append(out, s.Text+" "+s.State)
	}
	return strings.Join(out, ", ")
}

func TestAWorkersStepsAreItsTaskListAroundTheOneItIsOn(t *testing.T) {
	list := func(done int) proto.Item {
		var tasks []proto.TaskItem
		for i := range 8 {
			status := "pending"
			if i < done {
				status = "completed"
			} else if i == done {
				status = "in_progress"
			}
			tasks = append(tasks, proto.TaskItem{Text: fmt.Sprint("s", i+1), Status: status})
		}
		return proto.Item{Kind: "tasks", Ts: 15, Tasks: tasks}
	}
	for _, c := range []struct {
		name, status string
		done         int
		want         string
		earlier      int
	}{
		{"just started", TaskWorking, 0, "s1 cur, s2 todo", 0},
		{"well in", TaskWorking, 5, "s3 done, s4 done, s5 done, s6 cur, s7 todo", 2},
		{"done", TaskCompleted, 8, "s4 done, s5 done, s6 done, s7 done, s8 done", 3},
		{"failed on one", TaskFailed, 7, "s4 done, s5 done, s6 done, s7 done, s8 fail", 3},
	} {
		s, task := worked(t, c.status, list(0), list(c.done))
		if steps, earlier, total := s.Work(task); texts(steps) != c.want || earlier != c.earlier || total != 8 {
			t.Errorf("%s: %s, %d earlier of %d", c.name, texts(steps), earlier, total)
		}
	}
}

func TestAWorkerWithNoTaskListShowsTheToolsItRanForThisTask(t *testing.T) {
	call := func(ts int64, command, parent string) proto.Item {
		return proto.Item{Kind: "tool", Ts: ts, ParentToolUseID: parent, Call: &proto.ToolCall{Name: "Bash", Status: "ok", Detail: proto.ToolDetail{Kind: "shell", Command: command}}}
	}
	s, task := worked(t, TaskCompleted, call(5, "before", ""), call(11, "one", ""), call(12, "a sub-agent's", "x"), call(13, "two", ""),
		call(14, "three", ""), call(15, "four", ""), call(16, "five", ""), call(17, "six", ""), call(21, "after", ""))
	if steps, earlier, total := s.Work(task); texts(steps) != "two done, three done, four done, five done, six done" || earlier != 1 || total != 6 {
		t.Fatalf("%s, %d earlier of %d", texts(steps), earlier, total)
	}
}

func TestACommandThatFailedIsAFailedStepThoughTheWorkerWentOn(t *testing.T) {
	call := func(ts int64, status string) proto.Item {
		return proto.Item{Kind: "tool", Ts: ts, Call: &proto.ToolCall{Name: "Bash", Status: status, Detail: proto.ToolDetail{Kind: "shell", Command: "go test"}}}
	}
	s, task := worked(t, TaskWorking, call(11, "error"), call(12, "ok"), call(13, "running"))
	if steps, _, _ := s.Work(task); texts(steps) != "go test fail, go test done, go test cur" {
		t.Fatal(texts(steps))
	}
}

func TestAnAskOfAWorkerTellsItsTasksClients(t *testing.T) {
	st := parentState("working", 0)
	task := Delegation{TaskID: "t", ParentID: "p", ChildID: "kid", Status: TaskWorking}
	st.Task = &task
	d, err := decide(st, NewCommand("o", CmdRequestOpen, "kid", RequestPayload{RequestID: "r", Kind: "permission"}))
	if err != nil || len(d.Delegations) != 1 || d.Delegations[0] != task {
		t.Fatalf("opened: %+v, %v", d, err)
	}
	st.Request = &d.Requests[0]
	if d, err = decide(st, NewCommand("c", CmdRequestClose, "kid", RequestPayload{RequestID: "r"})); err != nil || len(d.Delegations) != 1 {
		t.Fatalf("closed: %+v, %v", d, err)
	}
}
