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
	"unicode"
	"unicode/utf8"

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
//
// That is where a picture goes when nothing else is said. The caller may say
// (2026-12-19; hybrid's agent, at the user's word): --drive-folder <name>, a
// folder of the Drive that is there already, in place of the year's, and
// --name <name>, in place of the day's next. A folder that is named is never
// made, since a slip in its name would make one. A name that is given keeps
// what was typed less a picture's extension, takes the extension of what the
// file is (org_chart.jpg for a PNG is org_chart.png), and where the folder
// has a file of that name becomes org_chart_2: Drive would hold two of one
// name, and a note's reader could not tell them apart. Either difference is
// said on stderr. A folder other than the year's is not one the other
// machine's index reads.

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
	// named is whether a folder has a file with a name.
	named(folderID, name string) (bool, error)
	upload(folderID, name, contentType string, data io.Reader) (id string, err error)
}

// RunUploadImage is the flag, returning a process exit code. folder and name
// are --drive-folder's and --name's values, "" for one that was not given.
func RunUploadImage(path, folder, name string) int {
	service, err := auth.GetDriveServiceHeadless()
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: Google Drive unavailable: %v (vimango --gdrive-auth signs in)\n", err)
		return 1
	}
	ctx, cancel := context.WithTimeout(context.Background(), uploadTimeout)
	defer cancel()
	return uploadImage(path, folder, name, googleDrive{service, ctx}, time.Now(), os.Stdout, os.Stderr)
}

// uploadImage is --upload-image itself. folder and given are the folder and
// the name the caller asked for, "" for the year's folder and the day's next
// name. Stdout: "image 2026-12-16_003.jpg uploaded to photos_2026:
// gdrive:<id>", the last word being what a note names the picture by, and
// the name and folder the ones it has. Exit 1 with the reason on stderr, and
// nothing uploaded, when it cannot be done.
func uploadImage(path, folder, given string, to photoDrive, now time.Time, stdout, stderr io.Writer) int {
	data, kind, err := readPicture(path)
	if err != nil {
		fmt.Fprintf(stderr, "Error: %v; nothing was uploaded\n", err)
		return 1
	}
	base, typed := "", ""
	if given != "" {
		if base, typed, err = givenPhotoName(given); err != nil {
			fmt.Fprintf(stderr, "Error: %v; nothing was uploaded\n", err)
			return 1
		}
	}

	theYears := folder == ""
	if theYears {
		folder = "photos_" + now.Format("2006")
	}
	folderID, err := to.folder(folder)
	if err == nil && folderID == "" {
		if !theYears {
			fmt.Fprintf(stderr, "Error: there is no Drive folder named %q (a folder that is named is not made); nothing was uploaded\n", folder)
			return 1
		}
		folderID, err = to.makeFolder(folder)
	}
	if err != nil {
		fmt.Fprintf(stderr, "Error: could not find the Drive folder %s: %v; nothing was uploaded\n", folder, err)
		return 1
	}

	var name string
	if base == "" {
		// a name of today's was made today, and a day more allows for a clock
		// and a time zone that are not this machine's
		taken, err := to.namesSince(folderID, now.Add(-36*time.Hour))
		if err != nil {
			fmt.Fprintf(stderr, "Error: could not list the Drive folder %s: %v; nothing was uploaded\n", folder, err)
			return 1
		}
		name = nextPhotoName(now, taken, kind.extension)
	} else {
		name, err = freePhotoName(to, folderID, base, kind.extension)
		if err != nil {
			fmt.Fprintf(stderr, "Error: could not look in the Drive folder %s: %v; nothing was uploaded\n", folder, err)
			return 1
		}
		if typed != "" && !kind.typedAs(typed) {
			fmt.Fprintf(stderr, "the picture is a %s: its name ends %s, not %s\n", kind.word, kind.extension, typed)
		}
		if name != base+kind.extension {
			fmt.Fprintf(stderr, "%s has a file named %s: this one is named %s\n", folder, base+kind.extension, name)
		}
	}

	id, err := to.upload(folderID, name, kind.contentType, bytes.NewReader(data))
	if err != nil || id == "" {
		fmt.Fprintf(stderr, "Error: could not upload %s to the Drive folder %s: %v\n", path, folder, err)
		return 1
	}
	fmt.Fprintf(stdout, "image %s uploaded to %s: gdrive:%s\n", name, folder, id)
	return 0
}

// pictureKind is a kind of picture that is uploaded.
type pictureKind struct{ contentType, extension, word string }

var pictureKinds = []pictureKind{{"image/jpeg", ".jpg", "JPEG"}, {"image/png", ".png", "PNG"}}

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

// pictureExtensions are what a name is typed with that only says it is a
// picture: the name given is taken without one, and gets the extension of
// what the file is.
var pictureExtensions = []string{".jpg", ".jpeg", ".png", ".heic", ".heif", ".gif", ".tif", ".tiff", ".webp", ".bmp"}

// typedAs is whether a name typed with an extension says this kind.
func (k pictureKind) typedAs(extension string) bool {
	extension = strings.ToLower(extension)
	return extension == k.extension || (k.extension == ".jpg" && extension == ".jpeg")
}

// givenPhotoName is a name the caller asked for, without a picture's
// extension, and that extension as typed ("" for none), or why it cannot
// be a file's name here.
func givenPhotoName(given string) (name, typed string, err error) {
	name = strings.TrimSpace(given)
	for _, ext := range pictureExtensions {
		if len(name) >= len(ext) && strings.EqualFold(name[len(name)-len(ext):], ext) {
			typed = name[len(name)-len(ext):]
			name = strings.TrimSpace(name[:len(name)-len(ext)])
			break
		}
	}
	switch {
	case name == "":
		return "", "", fmt.Errorf("%q is no name for a picture", given)
	case strings.HasPrefix(name, "."):
		return "", "", fmt.Errorf("a picture's name cannot begin with a dot (%q)", given)
	case strings.ContainsAny(name, "/\\"):
		return "", "", fmt.Errorf("a picture's name cannot hold a slash (%q): it is a name, and the folder is --drive-folder's", given)
	case utf8.RuneCountInString(name) > 120:
		return "", "", fmt.Errorf("a picture's name is at most 120 characters")
	}
	for _, r := range name {
		if unicode.IsControl(r) {
			return "", "", fmt.Errorf("a picture's name is one line of text")
		}
	}
	return name, typed, nil
}

// freePhotoName is base with the extension, or with _2, _3 and so on before
// it where the folder has a file of the name already.
func freePhotoName(to photoDrive, folderID, base, extension string) (string, error) {
	name := base + extension
	for n := 2; ; n++ {
		taken, err := to.named(folderID, name)
		if err != nil {
			return "", err
		}
		if !taken {
			return name, nil
		}
		if n > 200 {
			return "", fmt.Errorf("%s and two hundred like it are there already", base+extension)
		}
		name = fmt.Sprintf("%s_%d%s", base, n, extension)
	}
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

func (d googleDrive) named(folderID, name string) (bool, error) {
	found, err := d.service.Files.List().Context(d.ctx).
		Q(fmt.Sprintf("name = %s and %s in parents and trashed = false", quoted(name), quoted(folderID))).
		PageSize(1).Fields("files(id)").Do()
	if err != nil {
		return false, err
	}
	return len(found.Files) > 0, nil
}

func (d googleDrive) upload(folderID, name, contentType string, data io.Reader) (string, error) {
	made, err := d.service.Files.Create(&drive.File{Name: name, Parents: []string{folderID}}).Context(d.ctx).
		Media(data, googleapi.ContentType(contentType)).Fields("id").Do()
	if err != nil {
		return "", err
	}
	return made.Id, nil
}
