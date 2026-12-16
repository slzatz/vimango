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
	var stdout, stderr bytes.Buffer
	code := uploadImage(path, to, now, &stdout, &stderr)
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
}
