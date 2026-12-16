package main

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/slzatz/vimango/auth"
	"google.golang.org/api/drive/v3"
	"google.golang.org/api/googleapi"
)

// --upload-image <file>: a picture on this machine is put on Google Drive,
// where a note's ![](gdrive:ID) can show it, and its id is printed. Headless.
// For vimango_hybrid, whose agent is handed a picture to put in a note; the
// sign-in is the one the previews read Drive images with (token.json), which
// has always been for the whole of Drive.
//
// Where it goes and what it is called are not vimango's to choose: Steve's
// photos reach Drive through his agent on another machine (its upload-photo
// skill), which files them in a folder named for the year, photos_2026,
// under names of the day and a count, 2026-12-16_003.jpg, and indexes that
// folder for search whenever it next looks. So a picture uploaded here goes
// in the same folder under the next name of the day, and is found by that
// index like any other. Change the rule there, change it here.
//
// JPEG and PNG, which is what that folder holds and that index reads. A host
// with a picture of another kind (HEIC, most of what a Mac's camera roll
// is) converts it first; hybrid does.

const (
	driveFolderType = "application/vnd.google-apps.folder"
	// More than any photograph, and little enough to hold in memory.
	uploadLimit   = 100 << 20
	uploadTimeout = 3 * time.Minute
)

// photoDrive is what an upload asks of Google Drive.
type photoDrive interface {
	// folder is the id of the folder with a name, "" when there is none.
	folder(name string) (id string, err error)
	makeFolder(name string) (id string, err error)
	// namesSince is the names of the files in a folder made since a time.
	namesSince(folderID string, since time.Time) ([]string, error)
	upload(folderID, name, contentType string, data io.Reader) (id string, err error)
}

// RunUploadImage is the flag, returning a process exit code.
func RunUploadImage(path string) int {
	service, err := auth.GetDriveServiceHeadless()
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: Google Drive unavailable: %v (vimango --gdrive-auth signs in)\n", err)
		return 1
	}
	ctx, cancel := context.WithTimeout(context.Background(), uploadTimeout)
	defer cancel()
	return uploadImage(path, googleDrive{service, ctx}, time.Now(), os.Stdout, os.Stderr)
}

// uploadImage is --upload-image itself. Stdout: "image 2026-12-16_003.jpg
// uploaded to photos_2026: gdrive:<id>", the last word being what a note
// names the picture by. Exit 1 with the reason on stderr, and nothing
// uploaded, when it cannot be done.
func uploadImage(path string, to photoDrive, now time.Time, stdout, stderr io.Writer) int {
	data, kind, err := readPicture(path)
	if err != nil {
		fmt.Fprintf(stderr, "Error: %v; nothing was uploaded\n", err)
		return 1
	}

	folder := "photos_" + now.Format("2006")
	folderID, err := to.folder(folder)
	if err == nil && folderID == "" {
		folderID, err = to.makeFolder(folder)
	}
	if err != nil {
		fmt.Fprintf(stderr, "Error: could not find the Drive folder %s: %v; nothing was uploaded\n", folder, err)
		return 1
	}
	// a name of today's was made today, and a day more allows for a clock
	// and a time zone that are not this machine's
	taken, err := to.namesSince(folderID, now.Add(-36*time.Hour))
	if err != nil {
		fmt.Fprintf(stderr, "Error: could not list the Drive folder %s: %v; nothing was uploaded\n", folder, err)
		return 1
	}
	name := nextPhotoName(now, taken, kind.extension)

	id, err := to.upload(folderID, name, kind.contentType, bytes.NewReader(data))
	if err != nil || id == "" {
		fmt.Fprintf(stderr, "Error: could not upload %s to the Drive folder %s: %v\n", path, folder, err)
		return 1
	}
	fmt.Fprintf(stdout, "image %s uploaded to %s: gdrive:%s\n", name, folder, id)
	return 0
}

// pictureKind is a kind of picture that is uploaded.
type pictureKind struct{ contentType, extension string }

var pictureKinds = []pictureKind{{"image/jpeg", ".jpg"}, {"image/png", ".png"}}

// readPicture is the file's bytes and which kind of picture they are, by
// what they are and not by the file's name.
func readPicture(path string) ([]byte, pictureKind, error) {
	info, err := os.Stat(path)
	switch {
	case err != nil:
		return nil, pictureKind{}, fmt.Errorf("could not read %s: %w", path, err)
	case info.IsDir():
		return nil, pictureKind{}, fmt.Errorf("%s is a folder", path)
	case info.Size() > uploadLimit:
		return nil, pictureKind{}, fmt.Errorf("%s is %d MB, more than the %d that is uploaded", path, info.Size()>>20, uploadLimit>>20)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, pictureKind{}, fmt.Errorf("could not read %s: %w", path, err)
	}
	found := http.DetectContentType(data)
	for _, kind := range pictureKinds {
		if found == kind.contentType {
			return data, kind, nil
		}
	}
	return nil, pictureKind{}, fmt.Errorf("%s is not a JPEG or a PNG picture (it is %s)", path, found)
}

var photoNumber = regexp.MustCompile(`^_(\d+)\.`)

// nextPhotoName is the day's next name: the date, and a count one more than
// the highest a name of that date has among taken, whatever its kind.
func nextPhotoName(now time.Time, taken []string, extension string) string {
	day := now.Format("2006-01-02")
	highest := 0
	for _, name := range taken {
		rest, ok := strings.CutPrefix(name, day)
		if !ok {
			continue
		}
		if m := photoNumber.FindStringSubmatch(rest); m != nil {
			if n, err := strconv.Atoi(m[1]); err == nil && n > highest {
				highest = n
			}
		}
	}
	return fmt.Sprintf("%s_%03d%s", day, highest+1, extension)
}

// googleDrive is Google Drive itself.
type googleDrive struct {
	service *drive.Service
	ctx     context.Context
}

// quoted is a string as a Drive query holds one.
func quoted(s string) string {
	return "'" + strings.NewReplacer("\\", "\\\\", "'", "\\'").Replace(s) + "'"
}

func (d googleDrive) folder(name string) (string, error) {
	// the oldest with the name, should there be two
	found, err := d.service.Files.List().Context(d.ctx).
		Q(fmt.Sprintf("name = %s and mimeType = %s and trashed = false", quoted(name), quoted(driveFolderType))).
		OrderBy("createdTime").PageSize(1).Fields("files(id)").Do()
	if err != nil || len(found.Files) == 0 {
		return "", err
	}
	return found.Files[0].Id, nil
}

func (d googleDrive) makeFolder(name string) (string, error) {
	made, err := d.service.Files.Create(&drive.File{Name: name, MimeType: driveFolderType}).Context(d.ctx).Fields("id").Do()
	if err != nil {
		return "", err
	}
	return made.Id, nil
}

func (d googleDrive) namesSince(folderID string, since time.Time) (names []string, err error) {
	query := fmt.Sprintf("%s in parents and trashed = false and createdTime > %s", quoted(folderID), quoted(since.UTC().Format(time.RFC3339)))
	err = d.service.Files.List().Context(d.ctx).Q(query).PageSize(1000).Fields("nextPageToken, files(name)").
		Pages(d.ctx, func(page *drive.FileList) error {
			for _, f := range page.Files {
				names = append(names, f.Name)
			}
			return nil
		})
	return names, err
}

func (d googleDrive) upload(folderID, name, contentType string, data io.Reader) (string, error) {
	made, err := d.service.Files.Create(&drive.File{Name: name, Parents: []string{folderID}}).Context(d.ctx).
		Media(data, googleapi.ContentType(contentType)).Fields("id").Do()
	if err != nil {
		return "", err
	}
	return made.Id, nil
}
