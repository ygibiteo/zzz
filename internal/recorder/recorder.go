// Package recorder saves what zzz sees, for bug reports and to add new icon looks: crops of the skill cluster only,
// never the UID strip. The recorder writes twice a second while it is on and keeps the newest 500 MB; a snapshot
// saves one frame on demand; icons that matched neither weapon are saved as candidate new looks, once a minute.
package recorder

import (
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"sort"
	"time"
)

// Rates and caps that keep zzz's folders from filling the disk.
const (
	every       = 500 * time.Millisecond // between recorded crops
	maxBytes    = 500 << 20              // all recordings together; the oldest files go first
	unknownGap  = time.Minute            // between candidate looks of one slot
	maxUnknowns = 200                    // candidate looks kept
)

// Meta is saved next to each crop: enough to replay it through the engine.
type Meta struct {
	At      time.Time `json:"at"`
	ClientW int       `json:"clientW"`
	ClientH int       `json:"clientH"`
	CropX   int       `json:"cropX"` // where the crop starts in the client area
	CropY   int       `json:"cropY"`
	Layout  string    `json:"layout,omitempty"`
	Notes   []string  `json:"notes,omitempty"` // what zzz concluded
}

// Recorder writes under a root folder (%AppData%\zzz). One goroutine owns it: the app's detection worker.
type Recorder struct {
	root        string
	last        time.Time            // when the last crop was recorded
	session     string               // the recording's folder name, from its first crop; "" between recordings
	lastUnknown map[string]time.Time // per slot, the last candidate look saved
	written     int64                // bytes recorded since the folder was last trimmed
}

// New records under root.
func New(root string) *Recorder {
	return &Recorder{root: root, lastUnknown: map[string]time.Time{}}
}

// Record saves the crop if the recorder is due (twice a second).
func (r *Recorder) Record(img image.Image, m Meta) error {
	if m.At.Sub(r.last) < every {
		return nil
	}
	r.last = m.At
	if r.session == "" {
		r.session = m.At.Format("2006-01-02_15-04-05")
	}
	// One folder per recording, named by its start; files by the time of day, to the millisecond.
	dir := filepath.Join(r.root, "recordings", r.session)
	n, err := save(dir, m.At.Format("150405.000"), img, m)
	if err != nil {
		return err
	}
	r.written += n
	// Trimming walks the folder, so it runs every 10 MB written, not every frame.
	if r.written > 10<<20 {
		r.written = 0
		return trim(filepath.Join(r.root, "recordings"), maxBytes)
	}
	return nil
}

// Stop ends the recording session; the next Record starts a new folder.
func (r *Recorder) Stop() { r.session = "" }

// Snapshot saves one frame into snapshots and returns its path.
func (r *Recorder) Snapshot(img image.Image, m Meta) (string, error) {
	dir := filepath.Join(r.root, "snapshots")
	name := m.At.Format("2006-01-02_15-04-05.000")
	_, err := save(dir, name, img, m)
	return filepath.Join(dir, name+".png"), err
}

// Unknown saves the crop showing an icon that matched neither weapon (a follow-up or state nobody captured), at most
// once a minute per slot, so the next release can add it as a look. slot ("q" or "special") says which icon.
func (r *Recorder) Unknown(slot string, img image.Image, m Meta) error {
	if m.At.Sub(r.lastUnknown[slot]) < unknownGap {
		return nil
	}
	r.lastUnknown[slot] = m.At
	dir := filepath.Join(r.root, "unknown-icons")
	if _, err := save(dir, m.At.Format("2006-01-02_15-04-05")+"-"+slot, img, m); err != nil {
		return err
	}
	// Each candidate is two files, its .png and its .json.
	return trimCount(dir, maxUnknowns*2)
}

// save writes img as name.png and m as name.json in dir, and returns how many bytes they take.
func save(dir, name string, img image.Image, m Meta) (int64, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return 0, err
	}
	f, err := os.Create(filepath.Join(dir, name+".png"))
	if err != nil {
		return 0, err
	}
	if err := png.Encode(f, img); err != nil {
		f.Close()
		return 0, err
	}
	info, _ := f.Stat()
	if err := f.Close(); err != nil {
		return 0, err
	}
	meta, _ := json.Marshal(m)
	if err := os.WriteFile(filepath.Join(dir, name+".json"), meta, 0o600); err != nil {
		return 0, err
	}
	if info == nil {
		return 0, nil
	}
	return info.Size() + int64(len(meta)), nil
}

// file is one file found by walk.
type file struct {
	path string
	size int64
	mod  time.Time
}

// walk lists every file under root, oldest first, with their total size. Files it can't read are skipped: trimming
// is best effort.
func walk(root string) ([]file, int64) {
	var files []file
	var total int64
	filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if info, err := d.Info(); err == nil {
			files = append(files, file{path, info.Size(), info.ModTime()})
			total += info.Size()
		}
		return nil
	})
	sort.Slice(files, func(i, j int) bool { return files[i].mod.Before(files[j].mod) })
	return files, total
}

// trim deletes the oldest files until the folder holds at most limit bytes, then empty folders.
func trim(root string, limit int64) error {
	files, total := walk(root)
	for _, f := range files {
		if total <= limit {
			break
		}
		if err := os.Remove(f.path); err == nil {
			total -= f.size
		}
	}
	entries, _ := os.ReadDir(root)
	for _, e := range entries {
		if e.IsDir() {
			os.Remove(filepath.Join(root, e.Name())) // only succeeds when empty
		}
	}
	return nil
}

// trimCount keeps the newest n files of a folder. Unlike trim, it stops at and reports the first file it can't
// delete.
func trimCount(dir string, n int) error {
	files, _ := walk(dir)
	for i := 0; i < len(files)-n; i++ {
		if err := os.Remove(files[i].path); err != nil {
			return fmt.Errorf("trimming %s: %w", dir, err)
		}
	}
	return nil
}
