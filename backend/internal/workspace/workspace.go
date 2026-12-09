package workspace

import (
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode/utf8"
)

var (
	ErrOutsideRoot = errors.New("path escapes workspace root")
	ErrNotFound    = errors.New("file not found")
	ErrTooLarge    = errors.New("file too large")
)

const (
	MaxPreviewBytes = 512 * 1024       // 512 KB for inline text preview
	MaxUploadBytes  = 50 * 1024 * 1024 // 50 MB max single upload
)

type Entry struct {
	Name       string `json:"name"`
	Path       string `json:"path"` // slash-separated relative path
	IsDir      bool   `json:"is_dir"`
	Size       int64  `json:"size"`
	ModifiedAt string `json:"modified_at"`
	Mime       string `json:"mime,omitempty"`
	IsImage    bool   `json:"is_image,omitempty"`
}

type FilePreview struct {
	Path      string `json:"path"`
	Name      string `json:"name"`
	Size      int64  `json:"size"`
	Mime      string `json:"mime"`
	IsText    bool   `json:"is_text"`
	IsImage   bool   `json:"is_image"`
	Truncated bool   `json:"truncated"`
	Content   string `json:"content,omitempty"`
}

func ResolveSafePath(root, rel string) (string, string, error) {
	if strings.TrimSpace(root) == "" {
		return "", "", errors.New("empty workspace root")
	}
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return "", "", err
	}
	if err := os.MkdirAll(absRoot, 0o755); err != nil {
		return "", "", err
	}
	realRoot, err := filepath.EvalSymlinks(absRoot)
	if err != nil {
		realRoot = absRoot
	}

	cleaned := filepath.Clean(strings.TrimPrefix(strings.ReplaceAll(rel, "\\", "/"), "/"))
	if cleaned == "." || cleaned == "" {
		return realRoot, "", nil
	}
	if cleaned == ".." || strings.HasPrefix(cleaned, ".."+string(os.PathSeparator)) {
		return "", "", ErrOutsideRoot
	}

	target := filepath.Join(realRoot, cleaned)
	// If target exists, verify symlink resolution stays inside root.
	if resolved, evalErr := filepath.EvalSymlinks(target); evalErr == nil {
		relCheck, relErr := filepath.Rel(realRoot, resolved)
		if relErr != nil || relCheck == ".." || strings.HasPrefix(relCheck, ".."+string(os.PathSeparator)) {
			return "", "", ErrOutsideRoot
		}
		target = resolved
	} else {
		relCheck, relErr := filepath.Rel(realRoot, target)
		if relErr != nil || relCheck == ".." || strings.HasPrefix(relCheck, ".."+string(os.PathSeparator)) {
			return "", "", ErrOutsideRoot
		}
	}

	finalRel, err := filepath.Rel(realRoot, target)
	if err != nil {
		return "", "", err
	}
	if finalRel == "." {
		finalRel = ""
	}
	return target, filepath.ToSlash(finalRel), nil
}

func ListDir(root, rel string) ([]Entry, error) {
	dirPath, cleanRel, err := ResolveSafePath(root, rel)
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(dirPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return []Entry{}, nil
		}
		return nil, err
	}
	out := make([]Entry, 0, len(entries))
	for _, de := range entries {
		name := de.Name()
		if name == ".DS_Store" || name == ".git" {
			continue
		}
		info, infoErr := de.Info()
		if infoErr != nil {
			continue
		}
		entryRel := name
		if cleanRel != "" {
			entryRel = cleanRel + "/" + name
		}
		mimeType := ""
		isImage := false
		if !de.IsDir() {
			mimeType = detectMime(name, nil)
			isImage = strings.HasPrefix(mimeType, "image/")
		}
		out = append(out, Entry{
			Name:       name,
			Path:       entryRel,
			IsDir:      de.IsDir(),
			Size:       info.Size(),
			ModifiedAt: info.ModTime().UTC().Format(time.RFC3339),
			Mime:       mimeType,
			IsImage:    isImage,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].IsDir != out[j].IsDir {
			return out[i].IsDir
		}
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	return out, nil
}

func ReadPreview(root, rel string) (FilePreview, error) {
	fullPath, cleanRel, err := ResolveSafePath(root, rel)
	if err != nil {
		return FilePreview{}, err
	}
	info, err := os.Stat(fullPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return FilePreview{}, ErrNotFound
		}
		return FilePreview{}, err
	}
	if info.IsDir() {
		return FilePreview{}, errors.New("target is a directory")
	}

	f, err := os.Open(fullPath)
	if err != nil {
		return FilePreview{}, err
	}
	defer func() { _ = f.Close() }()

	buf, err := io.ReadAll(io.LimitReader(f, MaxPreviewBytes+1))
	if err != nil {
		return FilePreview{}, err
	}
	truncated := false
	if len(buf) > MaxPreviewBytes {
		buf = buf[:MaxPreviewBytes]
		truncated = true
	}

	mimeType := detectMime(info.Name(), buf)
	isImage := strings.HasPrefix(mimeType, "image/")
	isText := !isImage && isProbablyText(buf, info.Name())

	preview := FilePreview{
		Path:      cleanRel,
		Name:      info.Name(),
		Size:      info.Size(),
		Mime:      mimeType,
		IsText:    isText,
		IsImage:   isImage,
		Truncated: truncated,
	}
	if isText {
		preview.Content = string(buf)
	}
	return preview, nil
}

func SaveUpload(root, originalName string, r io.Reader) (relPath, safeName, mimeType string, size int64, isImage bool, err error) {
	base := filepath.Base(strings.TrimSpace(originalName))
	if base == "" || base == "." || base == "/" {
		base = fmt.Sprintf("upload-%d.bin", time.Now().Unix())
	}
	base = sanitizeFileName(base)

	uploadsAbs, _, err := ResolveSafePath(root, "uploads")
	if err != nil {
		return "", "", "", 0, false, err
	}
	if err := os.MkdirAll(uploadsAbs, 0o755); err != nil {
		return "", "", "", 0, false, err
	}

	targetName := base
	targetPath := filepath.Join(uploadsAbs, targetName)
	if _, statErr := os.Stat(targetPath); statErr == nil {
		ext := filepath.Ext(base)
		stem := strings.TrimSuffix(base, ext)
		targetName = fmt.Sprintf("%s-%d%s", stem, time.Now().UnixMilli()%100000, ext)
		targetPath = filepath.Join(uploadsAbs, targetName)
	}

	f, err := os.OpenFile(targetPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return "", "", "", 0, false, err
	}
	limited := io.LimitReader(r, MaxUploadBytes+1)
	written, copyErr := io.Copy(f, limited)
	closeErr := f.Close()
	if copyErr != nil {
		_ = os.Remove(targetPath)
		return "", "", "", 0, false, copyErr
	}
	if closeErr != nil {
		_ = os.Remove(targetPath)
		return "", "", "", 0, false, closeErr
	}
	if written > MaxUploadBytes {
		_ = os.Remove(targetPath)
		return "", "", "", 0, false, ErrTooLarge
	}

	head := make([]byte, 512)
	if rf, openErr := os.Open(targetPath); openErr == nil {
		n, _ := rf.Read(head)
		_ = rf.Close()
		head = head[:n]
	} else {
		head = nil
	}
	mimeType = detectMime(targetName, head)
	return "uploads/" + targetName, targetName, mimeType, written, strings.HasPrefix(mimeType, "image/"), nil
}

func detectMime(name string, head []byte) string {
	ext := strings.ToLower(filepath.Ext(name))
	if ext != "" {
		if m := mime.TypeByExtension(ext); m != "" {
			return m
		}
		switch ext {
		case ".md", ".markdown":
			return "text/markdown; charset=utf-8"
		case ".ts", ".tsx", ".vue", ".go", ".py", ".rs", ".yaml", ".yml", ".toml", ".sh", ".jsonl", ".sql":
			return "text/plain; charset=utf-8"
		}
	}
	if len(head) > 0 {
		return http.DetectContentType(head)
	}
	return "application/octet-stream"
}

func isProbablyText(data []byte, name string) bool {
	if len(data) == 0 {
		return true
	}
	for _, b := range data {
		if b == 0 {
			return false
		}
	}
	if utf8.Valid(data) {
		return true
	}
	ext := strings.ToLower(filepath.Ext(name))
	switch ext {
	case ".txt", ".md", ".json", ".yaml", ".yml", ".csv", ".log", ".go", ".ts", ".js", ".py", ".vue", ".html", ".css":
		return true
	}
	return false
}

func sanitizeFileName(name string) string {
	replacer := strings.NewReplacer("/", "_", "\\", "_", "\x00", "", "..", "_")
	out := strings.TrimSpace(replacer.Replace(name))
	if out == "" {
		return "file"
	}
	return out
}
