package main

import (
	"bytes"
	"fmt"
	"strings"
	"testing"

	"github.com/slzatz/vimango/internal/localdb"
	"github.com/slzatz/vimango/internal/store"
)

func listRun(context, folder string, limit int) run {
	var stdout, stderr bytes.Buffer
	code := listNotes(context, folder, limit, &stdout, &stderr)
	return run{code, stdout.String(), stderr.String()}
}

func searchRun(query string, limit int) run {
	var stdout, stderr bytes.Buffer
	code := searchNotes(query, limit, &stdout, &stderr)
	return run{code, stdout.String(), stderr.String()}
}

// listWorkspace is renderWorkspace's note (tid 77, "Harbour tides", in
// work and plans, starred) and two more that have not synced: "Tide
// tables" in plans, and "Shopping" in neither.
func listWorkspace(t *testing.T) (notes *store.Store, synced, tides, shopping int) {
	t.Helper()
	synced = renderWorkspace(t, "", "Harbour tides", "spring tides at the harbour\nand neap tides")
	notes = workspaceStore(t)
	uuids := map[store.Kind]string{}
	for kind, title := range map[store.Kind]string{store.Context: "work", store.Folder: "plans"} {
		if _, err := notes.AddContainer(kind, title, false); err != nil {
			t.Fatal(err)
		}
		uuids[kind], _ = notes.ContainerUUID(kind, title)
	}
	var err error
	if tides, err = notes.Add("Tide\ttables", false, localdb.DefaultContextUUID, uuids[store.Folder]); err != nil {
		t.Fatal(err)
	}
	if shopping, err = notes.Add("Shopping", false, localdb.DefaultContextUUID, localdb.DefaultFolderUUID); err != nil {
		t.Fatal(err)
	}
	for _, err := range []error{
		notes.SetNote(tides, "high-water times, c++ and foo-bar"),
		notes.SetNote(shopping, "milk"),
		notes.SetContext(synced, uuids[store.Context]),
		notes.SetFolder(synced, uuids[store.Folder]),
		notes.SetStar(store.Task, synced, true),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	for id, stamp := range map[int]string{synced: "2026-12-01 10:00:00", tides: "2026-12-02 10:00:00", shopping: "2026-12-03 10:00:00"} {
		inWorkspace(t, "UPDATE task SET modified=? WHERE id=?;", stamp, id)
	}
	return notes, synced, tides, shopping
}

// A list is a line of headings and a line a note, last modified first, each
// beginning with the number that names the note to the other flags: its
// tid, or local:<id> for a note that has not synced.
func TestListNotes(t *testing.T) {
	_, _, tides, shopping := listWorkspace(t)

	all := listRun("", "", 0)
	want := listHeader +
		fmt.Sprintf("local:%d\t2026-12-03 10:00:00\t-\tnone\tnone\tShopping\n", shopping) +
		fmt.Sprintf("local:%d\t2026-12-02 10:00:00\t-\tnone\tplans\tTide tables\n", tides) + // the tab in its title would have been a field's end
		fmt.Sprintf("%d\t2026-12-01 10:00:00\t*\twork\tplans\tHarbour tides\n", tid)
	if all.code != 0 || all.out != want || all.err != "" {
		t.Errorf("--list-notes: exit %d, stderr %q, stdout:\n%swant:\n%s", all.code, all.err, all.out, want)
	}

	for _, filtered := range []struct {
		context, folder string
		titles          []string
	}{
		{"", "plans", []string{"Tide tables", "Harbour tides"}},
		{"work", "", []string{"Harbour tides"}},
		{"work", "plans", []string{"Harbour tides"}},
		{"none", "none", []string{"Shopping"}},
	} {
		r := listRun(filtered.context, filtered.folder, 0)
		lines := strings.Split(strings.TrimSuffix(r.out, "\n"), "\n")[1:]
		if r.code != 0 || len(lines) != len(filtered.titles) {
			t.Errorf("--list-notes --context %q --folder %q: exit %d, %q", filtered.context, filtered.folder, r.code, r.out)
			continue
		}
		for i, title := range filtered.titles {
			if !strings.HasSuffix(lines[i], "\t"+title) {
				t.Errorf("--list-notes --context %q --folder %q: line %d is %q, want %s", filtered.context, filtered.folder, i, lines[i], title)
			}
		}
	}
}

// A list cut short says how many notes there are: whoever is about to act
// on "the notes in the folder" must not take the first few for all of them.
// And a folder that does not exist is not a folder with no notes.
func TestListNotesSaysWhatItDidNotShow(t *testing.T) {
	listWorkspace(t)

	cut := listRun("", "", 2)
	if cut.code != 0 || strings.Count(cut.out, "\n") != 3 || !strings.Contains(cut.err, "2 of 3 notes shown") || !strings.Contains(cut.err, "--limit 3") {
		t.Errorf("--list-notes --limit 2: %+v", cut)
	}
	if whole := listRun("", "plans", 2); whole.code != 0 || whole.err != "" {
		t.Errorf("--list-notes of two notes with --limit 2: %+v; want nothing said, all being shown", whole)
	}
	for _, r := range []run{listRun("", "no such folder", 0), listRun("no such context", "plans", 0)} {
		if r.code != 1 || r.out != "" || !strings.Contains(r.err, "there is no") {
			t.Errorf("--list-notes of a container that is not there: %+v", r)
		}
	}
	empty := listRun("work", "none", 0)
	if empty.code != 0 || empty.out != listHeader || empty.err != "" {
		t.Errorf("--list-notes where there are none: %+v; want the headings alone", empty)
	}
}

// A search is FTS5's, in a list's form; text that is no FTS5 query is
// searched for as a phrase, and that is said.
func TestSearchNotes(t *testing.T) {
	_, _, tides, _ := listWorkspace(t)

	r := searchRun("tides", 20)
	if r.code != 0 || r.err != "" || !strings.HasPrefix(r.out, listHeader) || !strings.Contains(r.out, "\tHarbour tides\n") || strings.Contains(r.out, "Shopping") {
		t.Errorf("--search-notes tides: %+v", r)
	}
	if r := searchRun("harbour OR milk", 20); r.code != 0 || strings.Count(r.out, "\n") != 3 {
		t.Errorf("--search-notes with OR: %+v; want two notes", r)
	}
	text := searchRun("c++ and foo-bar", 20)
	if text.code != 0 || !strings.Contains(text.out, fmt.Sprintf("local:%d\t", tides)) || !strings.Contains(text.err, "as a phrase") {
		t.Errorf("--search-notes of text that is no query: %+v", text)
	}
	if none := searchRun("zebra", 20); none.code != 0 || none.out != listHeader || none.err != "" {
		t.Errorf("--search-notes that finds nothing: %+v; want the headings alone", none)
	}
	if full := searchRun("tides OR milk OR times", 2); full.code != 0 || strings.Count(full.out, "\n") != 3 || !strings.Contains(full.err, "there may be more") {
		t.Errorf("--search-notes with as many matches as its limit: %+v", full)
	}
	if blank := searchRun("  ", 20); blank.code != 1 || blank.out != "" {
		t.Errorf("--search-notes of nothing: %+v", blank)
	}
}

// What a note is, less its text: the names the --set flags take, and the
// version --read-note would say.
func TestNoteInfo(t *testing.T) {
	_, synced, tides, _ := listWorkspace(t)
	info := func(n int, local bool) run {
		var stdout, stderr bytes.Buffer
		code := noteInfo(n, local, &stdout, &stderr)
		return run{code, stdout.String(), stderr.String()}
	}

	r := info(tid, false)
	want := fmt.Sprintf("tid: %d\nlocal id: %d\ntitle: Harbour tides\ncontext: work\nfolder: plans\nkeywords: \nstar: yes\narchived: no\ndeleted: no\n", tid, synced)
	if r.code != 0 || r.err != "" || !strings.HasPrefix(r.out, want) ||
		!strings.Contains(r.out, "\nmodified: 2026-12-01 10:00:00 UTC\n") ||
		!strings.HasSuffix(r.out, fmt.Sprintf("\ntext: 2 lines, version %s\n", versionRead(t, tid))) {
		t.Errorf("--note-info: exit %d, stderr %q, stdout:\n%s", r.code, r.err, r.out)
	}

	unsynced := info(tides, true)
	if unsynced.code != 0 || !strings.HasPrefix(unsynced.out, "tid: none (not synced yet") || !strings.Contains(unsynced.out, "\ntitle: Tide tables\n") {
		t.Errorf("--note-info --local-id of a note not synced: %+v", unsynced)
	}
	if none := info(tid+1000, false); none.code != 1 || none.out != "" || !strings.Contains(none.err, "no note with tid") {
		t.Errorf("--note-info of no note: %+v", none)
	}
}

func TestListContextsAndFolders(t *testing.T) {
	listWorkspace(t)
	list := func(kind store.Kind) run {
		var stdout, stderr bytes.Buffer
		code := listContainers(kind, &stdout, &stderr)
		return run{code, stdout.String(), stderr.String()}
	}

	if r := list(store.Folder); r.code != 0 || r.err != "" || r.out != "notes\tfolder\n1\tnone\n2\tplans\n" {
		t.Errorf("--list-folders: %+v", r)
	}
	if r := list(store.Context); r.code != 0 || r.err != "" || r.out != "notes\tcontext\n2\tnone\n1\twork\n" {
		t.Errorf("--list-contexts: %+v", r)
	}
}

// What is on the command line for a list: the flags with no value are
// found only where they are flags, and --limit is a number of notes.
func TestListFlags(t *testing.T) {
	for _, flag := range []string{"--list-notes", "--search-notes", "--note-info", "--list-contexts", "--list-folders", "--context", "--folder", "--limit"} {
		if !validFlags[flag] {
			t.Errorf("%s is not a valid flag", flag)
		}
	}
	if !flagGiven([]string{"vimango", "--list-notes", "--folder", "plans"}, "--list-notes") {
		t.Error("--list-notes was not found")
	}
	if flagGiven([]string{"vimango", "--search-notes", "--list-notes"}, "--list-notes") {
		t.Error("a search for the text --list-notes was read as the flag")
	}
	var stderr bytes.Buffer
	if limit, ok := limitGiven([]string{"vimango", "--list-notes"}, listLimit, &stderr); !ok || limit != listLimit {
		t.Errorf("no --limit: %d, %v", limit, ok)
	}
	if limit, ok := limitGiven([]string{"vimango", "--list-notes", "--limit", "0"}, listLimit, &stderr); !ok || limit != 0 {
		t.Errorf("--limit 0: %d, %v", limit, ok)
	}
	for _, bad := range []string{"-1", "many"} {
		if _, ok := limitGiven([]string{"vimango", "--list-notes", "--limit", bad}, listLimit, &stderr); ok {
			t.Errorf("--limit %s was taken", bad)
		}
	}
}
