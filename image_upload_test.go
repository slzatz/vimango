package main

import (
	"bytes"
	"errors"
	"image"
	"image/jpeg"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/slzatz/vimango/auth"
)

// fakeDrive is a Drive of one folder, or none.
type fakeDrive struct {
	folders  map[string]string // name: id
	names    []string
	uploaded []string // "folder id/name (content type, n bytes)"
	fail     error
}

func (d *fakeDrive) folder(name string) (string, error) { return d.folders[name], d.fail }

func (d *fakeDrive) makeFolder(name string) (string, error) {
	if d.folders == nil {
		d.folders = map[string]string{}
	}
	d.folders[name] = "made-" + name
	return d.folders[name], nil
}

func (d *fakeDrive) namesSince(string, time.Time) ([]string, error) { return d.names, nil }

func (d *fakeDrive) named(_ string, name string) (bool, error) {
	for _, n := range d.names {
		if n == name {
			return true, d.fail
		}
	}
	return false, d.fail
}

func (d *fakeDrive) upload(folderID, name, contentType string, data io.Reader) (string, error) {
	b, _ := io.ReadAll(data)
	d.uploaded = append(d.uploaded, folderID+"/"+name+" ("+contentType+", "+map[bool]string{true: "bytes", false: "empty"}[len(b) > 0]+")")
	return "id-of-" + name, nil
}

// picture writes a small picture of a kind into a file with a name.
func picture(t *testing.T, name, kind string) string {
	t.Helper()
	var b bytes.Buffer
	img := image.NewRGBA(image.Rect(0, 0, 4, 3))
	var err error
	switch kind {
	case "jpeg":
		err = jpeg.Encode(&b, img, nil)
	case "png":
		err = png.Encode(&b, img)
	default:
		b.WriteString("just text, whatever the file is called")
	}
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, b.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func uploadRun(path string, to photoDrive, now time.Time) run {
	return uploadRunTo(path, "", "", to, now)
}

// uploadRunTo is an upload with --drive-folder and --name, "" for neither.
func uploadRunTo(path, folder, name string, to photoDrive, now time.Time) run {
	var stdout, stderr bytes.Buffer
	code := uploadImage(path, folder, name, to, now, &stdout, &stderr)
	return run{code, stdout.String(), stderr.String()}
}

// A picture goes in the year's folder under the day's next name, which is
// counted from the names of that day and no other, and its kind is what the
// file is, whatever it is called. The line printed ends with the id.
func TestUploadImageNamesAndFilesThePicture(t *testing.T) {
	day := time.Date(2026, 12, 16, 9, 30, 0, 0, time.Local)
	to := &fakeDrive{
		folders: map[string]string{"photos_2026": "the-folder"},
		names:   []string{"2026-12-16_001.jpg", "2026-12-16_007.png", "2026-12-15_042.jpg", "2026-12-16 notes.jpg", "IMG_9000.jpg"},
	}
	r := uploadRun(picture(t, "IMG_1234.JPG", "jpeg"), to, day)
	if r.code != 0 || r.err != "" || r.out != "image 2026-12-16_008.jpg uploaded to photos_2026: gdrive:id-of-2026-12-16_008.jpg\n" {
		t.Errorf("--upload-image: %+v", r)
	}
	// called .jpg, and a PNG
	if r := uploadRun(picture(t, "screenshot.jpg", "png"), to, day); r.code != 0 || !strings.Contains(r.out, "image 2026-12-16_008.png uploaded") {
		t.Errorf("--upload-image of a PNG: %+v", r)
	}
	want := []string{"the-folder/2026-12-16_008.jpg (image/jpeg, bytes)", "the-folder/2026-12-16_008.png (image/png, bytes)"}
	if strings.Join(to.uploaded, "; ") != strings.Join(want, "; ") {
		t.Errorf("uploaded %v; want %v", to.uploaded, want)
	}

	// the first of a day, and of a year whose folder is not there yet
	newYear := &fakeDrive{}
	r = uploadRun(picture(t, "a.png", "png"), newYear, time.Date(2027, 1, 1, 0, 5, 0, 0, time.Local))
	if r.code != 0 || r.out != "image 2027-01-01_001.png uploaded to photos_2027: gdrive:id-of-2027-01-01_001.png\n" ||
		len(newYear.uploaded) != 1 || !strings.HasPrefix(newYear.uploaded[0], "made-photos_2027/") {
		t.Errorf("--upload-image into a year with no folder: %+v, %v", r, newYear.uploaded)
	}
}

// A folder that is named is the one it goes in, counted by its own names; a
// name that is given is its name, with the extension of what the file is
// and a number where the folder has the name already.
func TestUploadImageWhereAndAsWhatItIsTold(t *testing.T) {
	day := time.Date(2026, 12, 19, 14, 0, 0, 0, time.Local)
	to := &fakeDrive{
		folders: map[string]string{"photos_2026": "the-years", "doximity": "the-named"},
		names:   []string{"2026-12-19_004.jpg", "org_chart.jpg", "org_chart_2.jpg", "team.png"},
	}
	jpg, png := picture(t, "IMG_1.JPG", "jpeg"), picture(t, "shot.png", "png")
	for _, c := range []struct {
		what, path, folder, name, out, err string
	}{
		{"a folder alone", jpg, "doximity", "", "image 2026-12-19_005.jpg uploaded to doximity: gdrive:id-of-2026-12-19_005.jpg\n", ""},
		{"a name alone", jpg, "", "harbour", "image harbour.jpg uploaded to photos_2026: gdrive:id-of-harbour.jpg\n", ""},
		{"both", png, "doximity", "roster", "image roster.png uploaded to doximity: gdrive:id-of-roster.png\n", ""},
		{"a name typed with the extension", jpg, "", "harbour.jpg", "image harbour.jpg uploaded to photos_2026: gdrive:id-of-harbour.jpg\n", ""},
		{"a name typed .JPEG", jpg, "", " Harbour Office.JPEG ", "image Harbour Office.jpg uploaded to photos_2026: gdrive:id-of-Harbour Office.jpg\n", ""},
		{"a name typed .jpg for a PNG", png, "", "roster.jpg", "image roster.png uploaded to photos_2026: gdrive:id-of-roster.png\n",
			"the picture is a PNG: its name ends .png, not .jpg\n"},
		{"a name with a dot that is no extension", jpg, "", "plan v1.2", "image plan v1.2.jpg uploaded to photos_2026: gdrive:id-of-plan v1.2.jpg\n", ""},
		{"a name the folder has", jpg, "doximity", "org_chart.jpg", "image org_chart_3.jpg uploaded to doximity: gdrive:id-of-org_chart_3.jpg\n",
			"doximity has a file named org_chart.jpg: this one is named org_chart_3.jpg\n"},
		{"a name the folder has as another kind", jpg, "doximity", "team", "image team.jpg uploaded to doximity: gdrive:id-of-team.jpg\n", ""},
	} {
		if r := uploadRunTo(c.path, c.folder, c.name, to, day); r.code != 0 || r.out != c.out || r.err != c.err {
			t.Errorf("--upload-image with %s: %+v", c.what, r)
		}
	}
	if got := to.uploaded[0] + "; " + to.uploaded[2]; got != "the-named/2026-12-19_005.jpg (image/jpeg, bytes); the-named/roster.png (image/png, bytes)" {
		t.Errorf("uploaded %v", to.uploaded)
	}

	// what is refused, with nothing uploaded and no folder made
	before := len(to.uploaded)
	for what, c := range map[string][2]string{
		"into a folder that is not there": {"doximty", ""},
		"under a name with a slash":       {"", "doximity/org_chart"},
		"under a name that is a dot file": {"", ".hidden"},
		"under a name of two lines":       {"", "org\nchart"},
		"under a name that is only .jpg":  {"", ".jpg"},
		"under a name of spaces":          {"", "   "},
		"under a name too long":           {"", strings.Repeat("x", 121)},
	} {
		if r := uploadRunTo(jpg, c[0], c[1], to, day); r.code != 1 || r.out != "" || !strings.Contains(r.err, "nothing was uploaded") {
			t.Errorf("--upload-image %s: %+v", what, r)
		}
	}
	if len(to.uploaded) != before || len(to.folders) != 2 {
		t.Errorf("after what was refused: uploaded %v, folders %v", to.uploaded[before:], to.folders)
	}
}

// What is no JPEG or PNG is not uploaded, nor a file that is not there, and
// nothing is when Drive cannot be asked.
func TestUploadImageThatCannotBeDone(t *testing.T) {
	day := time.Date(2026, 12, 16, 9, 30, 0, 0, time.Local)
	to := &fakeDrive{folders: map[string]string{"photos_2026": "the-folder"}}
	for name, path := range map[string]string{
		"of a file that is no picture": picture(t, "secrets.jpg", "text"),
		"of a file that is not there":  filepath.Join(t.TempDir(), "nothing.jpg"),
		"of a folder":                  t.TempDir(),
	} {
		if r := uploadRun(path, to, day); r.code != 1 || r.out != "" || !strings.Contains(r.err, "nothing was uploaded") {
			t.Errorf("--upload-image %s: %+v", name, r)
		}
	}
	to.fail = errors.New("no network")
	if r := uploadRun(picture(t, "a.jpg", "jpeg"), to, day); r.code != 1 || r.out != "" || !strings.Contains(r.err, "no network") {
		t.Errorf("--upload-image with no Drive: %+v", r)
	}
	if len(to.uploaded) != 0 {
		t.Errorf("uploaded %v; want nothing", to.uploaded)
	}
}

// Against Google Drive itself, changing nothing: that the year's folder is
// found and today's next name worked out, and that the sign-in may write
// (asking for a file id makes no file, and is refused to a sign-in that may
// only read). Run by hand, in ~/vimango, where the
// sign-in is: VIMANGO_DRIVE_LIVE=1 go test --tags fts5 -run TestLiveDrive -v .
func TestLiveDriveFolderAndNextName(t *testing.T) {
	if os.Getenv("VIMANGO_DRIVE_LIVE") != "1" {
		t.Skip("asks Google Drive: VIMANGO_DRIVE_LIVE=1")
	}
	service, err := auth.GetDriveServiceHeadless()
	if err != nil {
		t.Fatal(err)
	}
	to, now := googleDrive{service, t.Context()}, time.Now()
	folder := "photos_" + now.Format("2006")
	id, err := to.folder(folder)
	if err != nil || id == "" {
		t.Fatalf("the folder %s: id %q, %v", folder, id, err)
	}
	taken, err := to.namesSince(id, now.Add(-36*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.Files.GenerateIds().Count(1).Context(t.Context()).Do(); err != nil {
		t.Errorf("the sign-in may not write to Drive (vimango --gdrive-auth signs in again): %v", err)
	}
	t.Logf("%s is there; %d files made in the last day and a half; the next name is %s", folder, len(taken), nextPhotoName(now, taken, ".jpg"))

	// A folder that is named, VIMANGO_DRIVE_FOLDER: that it is there, and
	// the only one of its name, since the oldest is the one taken.
	if named := os.Getenv("VIMANGO_DRIVE_FOLDER"); named != "" {
		found, err := service.Files.List().Context(t.Context()).
			Q("name = " + quoted(named) + " and mimeType = " + quoted(driveFolderType) + " and trashed = false").
			Fields("files(id)").Do()
		if err != nil {
			t.Fatal(err)
		}
		id, err := to.folder(named)
		if err != nil || id == "" {
			t.Fatalf("the folder %s: id %q, %v", named, id, err)
		}
		taken, err := to.namesSince(id, now.Add(-36*time.Hour))
		if err != nil {
			t.Fatal(err)
		}
		free, err := freePhotoName(to, id, "vimango-live-test-name", ".jpg")
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("%s is there, %d folder(s) of that name; the next name is %s; an unused name stays %s",
			named, len(found.Files), nextPhotoName(now, taken, ".jpg"), free)
	}
}
