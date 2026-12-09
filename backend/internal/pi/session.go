package pi

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
)

type sessionRecord struct {
	ID       string `json:"id"`
	NativeID string `json:"nativeId"`
	File     string `json:"sessionFile"`
}

func prepareSession(directory, existingID string) (sessionRecord, error) {
	if existingID != "" {
		rec, err := loadSession(directory, existingID)
		if err == nil {
			return rec, nil
		}
	}
	// If session.json already exists and is valid, reuse it.
	if rec, err := loadSessionAny(directory); err == nil {
		return rec, nil
	}

	var nonce [16]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return sessionRecord{}, err
	}
	dir := filepath.Join(directory, "sessions")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return sessionRecord{}, err
	}
	path := filepath.Join(dir, hex.EncodeToString(nonce[:])+".jsonl")
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return sessionRecord{}, err
	}
	if err := f.Close(); err != nil {
		return sessionRecord{}, err
	}
	return sessionRecord{File: path}, nil
}

func loadSessionAny(directory string) (sessionRecord, error) {
	data, err := os.ReadFile(filepath.Join(directory, "session.json"))
	if err != nil {
		return sessionRecord{}, err
	}
	var record sessionRecord
	if json.Unmarshal(data, &record) != nil || record.NativeID == "" {
		return sessionRecord{}, errors.New("invalid session.json")
	}
	return validateSessionRecord(directory, record)
}

func loadSession(directory, id string) (sessionRecord, error) {
	rec, err := loadSessionAny(directory)
	if err != nil {
		return sessionRecord{}, err
	}
	if rec.ID != id {
		return sessionRecord{}, errors.New("native session id mismatch")
	}
	return rec, nil
}

func validateSessionRecord(directory string, record sessionRecord) (sessionRecord, error) {
	path, err := containedHistory(directory, record.File)
	if err != nil {
		return record, err
	}
	nativeID, err := historyIdentity(path)
	if err != nil {
		return record, err
	}
	if record.NativeID != "" && record.NativeID != nativeID {
		return record, errors.New("native history identity mismatch")
	}
	record.File = path
	record.NativeID = nativeID
	return record, nil
}

func containedHistory(directory, path string) (string, error) {
	root, err := filepath.EvalSymlinks(directory)
	if err != nil {
		return "", err
	}
	actual, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", errors.New("native history unavailable")
	}
	rel, err := filepath.Rel(root, actual)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
		return "", errors.New("native history outside session directory")
	}
	return actual, nil
}

func historyIdentity(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 65536), 16<<20)
	for scanner.Scan() {
		var entry struct {
			Type string `json:"type"`
			ID   string `json:"id"`
		}
		if json.Unmarshal(scanner.Bytes(), &entry) != nil {
			return "", errors.New("invalid native history json")
		}
		if entry.Type == "session" && entry.ID != "" {
			return entry.ID, nil
		}
		break
	}
	return "", errors.New("missing native session header")
}

func (c *Client) bindSession(ctx context.Context, directory string, record sessionRecord) error {
	state, err := c.GetState(ctx)
	if err != nil {
		return err
	}
	if state.SessionID == "" || filepath.Clean(state.SessionFile) != filepath.Clean(record.File) {
		return errors.New("pi did not bind expected native session file")
	}
	if record.NativeID != "" && state.SessionID != record.NativeID {
		return errors.New("pi replaced native session identity")
	}
	if record.ID == "" {
		record.ID = state.SessionID
	}
	record.NativeID = state.SessionID
	if err := saveSession(directory, record); err != nil {
		return err
	}
	c.session = record.ID
	return nil
}

func saveSession(directory string, record sessionRecord) error {
	data, err := json.MarshalIndent(record, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(directory, ".session-")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer func() { _ = os.Remove(tmpName) }()
	if _, err = tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err = tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err = tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpName, filepath.Join(directory, "session.json"))
}
