// Package storage saves uploaded files.
//
// Storage is the contract a backend implements; Local keeps files on disk.
// Register one for handlers with Provide, under the interface type:
//
//	aemeath.Provide[storage.Storage](app, storage.NewLocal("uploads"))
//
// and read it in a handler with aemeath.MustGet[storage.Storage](c).
//
// The package uses only the standard library and does not import aemeath.
package storage

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"mime"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// Storage is the contract implemented by every file storage backend.
type Storage interface {
	// Save stores src under a new name derived from filename and returns
	// that name. It stops with ctx.Err() when ctx is done: pass the
	// request's context, c.Context().
	Save(ctx context.Context, filename string, src io.Reader) (string, error)
	// Delete removes a stored file. A missing file is not an error.
	Delete(ctx context.Context, filename string) error
}

// Local stores files on the local disk.
//
// Files are private to the user running the server by default (mode 0600, in a
// 0750 directory), because uploads often hold personal documents. If another
// program must read them (a reverse proxy serving /uploads, for example), set
// FileMode and DirMode, for example 0o644 and 0o755.
type Local struct {
	UploadDir string
	FileMode  os.FileMode // default 0600
	DirMode   os.FileMode // default 0750
}

func (s *Local) fileMode() os.FileMode {
	if s.FileMode == 0 {
		return 0o600
	}
	return s.FileMode
}

func (s *Local) dirMode() os.FileMode {
	if s.DirMode == 0 {
		return 0o750
	}
	return s.DirMode
}

// NewLocal creates a Local storage, creating the directory if needed.
func NewLocal(uploadDir string) *Local {
	s := &Local{UploadDir: uploadDir}
	_ = os.MkdirAll(uploadDir, s.dirMode()) // Save retries and reports any error
	return s
}

// cleanName replaces control characters (newlines, tabs, NUL), invisible
// format characters (right-to-left override, zero-width space, ...) and the
// characters Windows does not allow in a file name (<>:"|?*) with "_", on
// every OS, so a stored name means the same file everywhere. Kept,
// "evil\u202Egnp.exe" displays as "evilexe.png" in a file list, and a
// newline forges lines in a log that prints the name. A colon matters most:
// on NTFS "x.html::$DATA" writes the file x.html (and "a.png:b" a hidden
// stream of a.png), slipping past the check that renames .html.
func cleanName(name string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || strings.ContainsRune(`<>:"|?*`, r) {
			return '_'
		}
		return r
	}, name)
}

// safeBase strips any directory part (both / and \ separators) from a
// client-supplied file name so it can never escape UploadDir, and cleans it
// with cleanName. Trailing dots and spaces are removed too, because Windows
// drops them when it creates the file ("x.html." would become "x.html").
func safeBase(filename string) string {
	if i := strings.LastIndexAny(filename, `/\`); i >= 0 {
		filename = filename[i+1:]
	}
	filename = strings.TrimRight(filepath.Base(cleanName(filename)), ". ")
	if filename == "" || filename == string(filepath.Separator) {
		return "file"
	}
	return filename
}

// maxNameBytes caps the client's part of a stored name. File systems take
// 255 bytes per name; with the time and random prefix (28 bytes) and a
// possible ".txt", 100 leaves room to spare.
const maxNameBytes = 100

// shorten cuts name to at most max bytes, on a character boundary, keeping
// its extension when the extension is short (16 bytes at most): a longer
// "extension" is just part of the name.
func shorten(name string, max int) string {
	if len(name) <= max {
		return name
	}
	ext := filepath.Ext(name)
	if len(ext) > 16 {
		ext = ""
	}
	base := name[:len(name)-len(ext)]
	cut := max - len(ext)
	for cut > 0 && !utf8.RuneStart(base[cut]) {
		cut--
	}
	return base[:cut] + ext
}

// activeExts are extensions a browser renders or runs (HTML, SVG, XML,
// JavaScript), or that a web server executes. An upload with one of them,
// served from your origin, is stored XSS or worse, whatever its first bytes
// look like (a PNG header followed by <script> passes accept:"image/png").
var activeExts = map[string]bool{
	".html": true, ".htm": true, ".xhtml": true, ".xht": true, ".shtml": true, ".mht": true, ".mhtml": true,
	".shtm": true, ".xhtm": true,
	".svg": true, ".svgz": true, ".xml": true, ".xsl": true, ".xslt": true,
	".xsd": true, ".rng": true, ".xbl": true, ".rdf": true, ".rdfs": true, ".owl": true, ".owx": true,
	".atom": true, ".rss": true, ".mml": true, ".mathml": true, ".xul": true,
	".js": true, ".mjs": true, ".cjs": true, ".jsm": true, ".es": true, ".swf": true, ".hta": true, ".htc": true,
	".php": true, ".phtml": true, ".phar": true, ".pht": true, ".phps": true,
	".php3": true, ".php4": true, ".php5": true, ".php6": true, ".php7": true, ".php8": true,
	".asp": true, ".aspx": true, ".jsp": true, ".cgi": true,
}

// activeType reports whether a browser renders or runs files of the type t.
// It covers the extensions activeExts does not know: which type an extension
// has comes from this system's own list, and .xsd was application/xml there.
func activeType(t string) bool {
	t, _, _ = mime.ParseMediaType(t)
	switch t {
	case "text/html", "application/xhtml+xml", "image/svg+xml", "text/xml", "application/xml", "application/xslt+xml",
		"application/rdf+xml", "application/mathml+xml", "application/atom+xml", "application/rss+xml",
		"text/javascript", "application/javascript", "application/ecmascript", "text/ecmascript":
		return true
	}
	return false
}

// neutralize appends ".txt" to a name with an active extension, so the file
// is served as plain text by Static, http.FileServer, nginx and the like.
func neutralize(name string) string {
	if ext := strings.ToLower(filepath.Ext(name)); activeExts[ext] || activeType(mime.TypeByExtension(ext)) {
		return name + ".txt"
	}
	return name
}

// untilDone reads r until ctx is done.
type untilDone struct {
	ctx context.Context
	r   io.Reader
}

func (u untilDone) Read(p []byte) (int, error) {
	if err := u.ctx.Err(); err != nil {
		return 0, err
	}
	return u.r.Read(p)
}

// Save writes src to a new file and returns the stored name. The stored name
// is "<unix time>_<random>_<original name>", so uploads with the same original
// name never overwrite each other. The original name is shortened to 100
// bytes (keeping its extension), since file systems refuse names over 255.
// Names with an extension a browser would
// render or run (.html, .svg, .js, ...) get ".txt" appended ("x.html" is
// stored as "..._x.html.txt"), so serving the upload folder cannot become
// stored XSS. Check the type with the accept tag to refuse
// such files instead.
func (s *Local) Save(ctx context.Context, filename string, src io.Reader) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if err := os.MkdirAll(s.UploadDir, s.dirMode()); err != nil {
		return "", fmt.Errorf("storage: failed to create upload directory: %w", err)
	}

	var rnd [8]byte
	if _, err := rand.Read(rnd[:]); err != nil {
		return "", fmt.Errorf("storage: failed to generate file name: %w", err)
	}
	stored := fmt.Sprintf("%d_%s_%s", time.Now().Unix(), hex.EncodeToString(rnd[:]), neutralize(shorten(safeBase(filename), maxNameBytes)))
	destPath := filepath.Join(s.UploadDir, stored)

	destFile, err := os.OpenFile(destPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, s.fileMode())
	if err != nil {
		return "", fmt.Errorf("storage: failed to create file: %w", err)
	}

	if _, err := io.Copy(destFile, untilDone{ctx, src}); err != nil {
		_ = destFile.Close()
		_ = os.Remove(destPath)
		return "", fmt.Errorf("storage: failed to save file: %w", err)
	}
	if err := destFile.Close(); err != nil {
		_ = os.Remove(destPath)
		return "", fmt.Errorf("storage: failed to save file: %w", err)
	}
	return stored, nil
}

// Delete removes a stored file. A missing file is not an error.
func (s *Local) Delete(ctx context.Context, filename string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	err := os.Remove(filepath.Join(s.UploadDir, safeBase(filename)))
	if err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("storage: failed to delete file: %w", err)
	}
	return nil
}

var _ Storage = (*Local)(nil)
