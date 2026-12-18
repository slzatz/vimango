package store

import (
	"fmt"
	"strings"
	"testing"
)

// file puts a note in a context and a folder, by their titles.
func file(t *testing.T, s *Store, id int, context, folder string) {
	t.Helper()
	if context != "" {
		uuid, err := s.ContainerUUID(Context, context)
		if err != nil {
			t.Fatal(err)
		}
		if err := s.SetContext(id, uuid); err != nil {
			t.Fatal(err)
		}
	}
	if folder != "" {
		uuid, err := s.ContainerUUID(Folder, folder)
		if err != nil {
			t.Fatal(err)
		}
		if err := s.SetFolder(id, uuid); err != nil {
			t.Fatal(err)
		}
	}
}

// at sets when a note was last modified, so that a list's order is the
// test's and not the second each was written in.
func at(t *testing.T, s *Store, id int, stamp string) {
	t.Helper()
	if _, err := s.DB().Exec("UPDATE task SET modified=? WHERE id=?;", stamp, id); err != nil {
		t.Fatal(err)
	}
}

func listedTitles(notes []Listed) string {
	var tt []string
	for _, n := range notes {
		tt = append(tt, n.Title)
	}
	return strings.Join(tt, " ")
}

// A library of five notes: three in context work, of which two in folder
// plans; one deleted and one archived, which no list shows.
func library(t *testing.T) (*Store, map[string]int) {
	t.Helper()
	s := newStore(t)
	for kind, title := range map[Kind]string{Context: "work", Folder: "plans"} {
		if _, err := s.AddContainer(kind, title, false); err != nil {
			t.Fatal(err)
		}
	}
	ids := map[string]int{}
	for i, n := range []struct{ title, text, context, folder string }{
		{"alpha", "tides at the harbour", "work", "plans"},
		{"beta", "tides and currents", "work", "plans"},
		{"gamma", "nothing about water", "work", ""},
		{"delta", "tides, deleted", "work", "plans"},
		{"epsilon", "tides, archived", "", "plans"},
		{"zeta", "at home", "", ""},
	} {
		id := add(t, s, n.title, n.text)
		file(t, s, id, n.context, n.folder)
		at(t, s, id, fmt.Sprintf("2026-12-0%d 10:00:00", i+1))
		ids[n.title] = id
	}
	if err := s.SetDeleted(Task, ids["delta"], true); err != nil {
		t.Fatal(err)
	}
	if err := s.SetArchived(ids["epsilon"], true); err != nil {
		t.Fatal(err)
	}
	at(t, s, ids["delta"], "2026-12-04 10:00:00")
	at(t, s, ids["epsilon"], "2026-12-05 10:00:00")
	synced(t, s, Task, ids["alpha"], 6776)
	return s, ids
}

// A list is the live notes, last modified first, in a context and a folder
// when they are given; each note comes with the titles of both and its tid.
func TestList(t *testing.T) {
	s, ids := library(t)

	for _, want := range []struct {
		context, folder string
		limit           int
		titles          string
		total           int
	}{
		{"", "", 0, "zeta gamma beta alpha", 4},
		{"work", "", 0, "gamma beta alpha", 3},
		{"", "plans", 0, "beta alpha", 2},
		{"work", "plans", 0, "beta alpha", 2},
		{"none", "none", 0, "zeta", 1},
		{"work", "", 2, "gamma beta", 3}, // cut short, and the total says so
		{"no such context", "", 0, "", 0},
	} {
		notes, total, err := s.List(want.context, want.folder, want.limit)
		if err != nil || listedTitles(notes) != want.titles || total != want.total {
			t.Errorf("List(%q, %q, %d) = %q, %d, %v; want %q, %d", want.context, want.folder, want.limit, listedTitles(notes), total, err, want.titles, want.total)
		}
	}

	notes, _, err := s.List("work", "plans", 0)
	if err != nil || len(notes) != 2 {
		t.Fatal(notes, err)
	}
	alpha := notes[1]
	if alpha.ID != ids["alpha"] || alpha.TID != 6776 || alpha.Context != "work" || alpha.Folder != "plans" || alpha.Modified != "2026-12-01 10:00:00" || alpha.Star {
		t.Errorf("alpha is listed as %+v", alpha)
	}
	if beta := notes[0]; beta.TID != 0 {
		t.Errorf("a note that has not synced is listed with tid %d", beta.TID)
	}
}

// Find is the live notes a full-text query matches, and text that is not a
// query finds its words as a phrase.
func TestFind(t *testing.T) {
	s, _ := library(t)

	notes, err := s.Find("tides", 0)
	if err != nil || len(notes) != 2 || !strings.Contains(listedTitles(notes), "alpha") || !strings.Contains(listedTitles(notes), "beta") {
		t.Errorf("Find(tides) = %q, %v; want alpha and beta, not the deleted or the archived note", listedTitles(notes), err)
	}
	if len(notes) == 2 && (notes[0].Context != "work" || notes[0].Folder != "plans") {
		t.Errorf("a found note is listed as %+v", notes[0])
	}
	if notes, err := s.Find("tides", 1); err != nil || len(notes) != 1 {
		t.Errorf("Find with a limit of 1 = %q, %v", listedTitles(notes), err)
	}
	if notes, err := s.Find("harbour OR home", 0); err != nil || len(notes) != 2 {
		t.Errorf("Find(harbour OR home) = %q, %v; want FTS5's own syntax to work", listedTitles(notes), err)
	}

	const text = `tides-at the "harbour"`
	if _, err := s.Find(text, 0); err == nil {
		t.Fatalf("Find(%q) parsed; the test wants text FTS5 cannot read", text)
	}
	if notes, err := s.Find(Phrase("tides at the harbour"), 0); err != nil || listedTitles(notes) != "alpha" {
		t.Errorf("Find of a phrase = %q, %v; want alpha", listedTitles(notes), err)
	}
	if notes, err := s.Find(Phrase(text), 0); err != nil || listedTitles(notes) != "alpha" {
		t.Errorf("Find(Phrase(%q)) = %q, %v; want alpha, the punctuation dropped", text, listedTitles(notes), err)
	}
}

// The contexts and the folders, each with the number of live notes List
// would show in it; a deleted container is not among them.
func TestContainersInUse(t *testing.T) {
	s, _ := library(t)
	gone, err := s.AddContainer(Folder, "gone", false)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetDeleted(Folder, gone, true); err != nil {
		t.Fatal(err)
	}

	show := func(used []Used) string {
		var parts []string
		for _, u := range used {
			parts = append(parts, fmt.Sprintf("%s:%d", u.Title, u.Notes))
		}
		return strings.Join(parts, " ")
	}
	if used, err := s.ContainersInUse(Folder); err != nil || show(used) != "none:2 plans:2" {
		t.Errorf("folders in use = %q, %v", show(used), err)
	}
	if used, err := s.ContainersInUse(Context); err != nil || show(used) != "none:1 work:3" {
		t.Errorf("contexts in use = %q, %v", show(used), err)
	}
	if _, err := s.ContainersInUse("keyword"); err == nil {
		t.Error("ContainersInUse counted notes by keyword")
	}
}
