package accounts

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// maxBackupBody caps what the client will read for a backup download.
var maxBackupBody int64 = 256 << 20

// maxJSONBody caps the small JSON replies of the backup endpoints.
var maxJSONBody int64 = 1 << 20

// BackupKey is the account's wrapped backup data key record.
type BackupKey struct {
	KeyID   string
	Wrapped []byte
	Salt    []byte
}

// BackupInfo describes one machine's stored backup.
type BackupInfo struct {
	Machine    string    `json:"machine"`
	Label      string    `json:"label"`
	Size       int       `json:"size"`
	Generation int       `json:"generation"`
	Stale      bool      `json:"stale"`
	CreatedAt  time.Time `json:"created_at"`
}

type backupKeyWire struct {
	KeyID   string `json:"key_id"`
	Wrapped string `json:"wrapped_key"`
	Salt    string `json:"kdf_salt"`
}

func (w backupKeyWire) decode() (*BackupKey, error) {
	wrapped, err := base64.StdEncoding.DecodeString(w.Wrapped)
	if err != nil {
		return nil, fmt.Errorf("decode backup key record: %w", err)
	}
	salt, err := base64.StdEncoding.DecodeString(w.Salt)
	if err != nil {
		return nil, fmt.Errorf("decode backup key record: %w", err)
	}
	return &BackupKey{KeyID: w.KeyID, Wrapped: wrapped, Salt: salt}, nil
}

// GetBackupKey fetches the account's backup key record, or (nil, nil) when
// none exists yet.
func (c *Client) GetBackupKey(accessToken string) (*BackupKey, error) {
	var w backupKeyWire
	if err := c.getJSON("/v1/backup-key", accessToken, &w); err != nil {
		if ae, ok := err.(*APIError); ok && ae.Status == 404 {
			return nil, nil
		}
		return nil, err
	}
	return w.decode()
}

// PutBackupKey stores the wrapped key. If another device won the race the
// server answers 409 with its record, which is returned instead.
func (c *Client) PutBackupKey(accessToken string, wrapped, salt []byte) (*BackupKey, error) {
	body, err := json.Marshal(map[string]string{
		"wrapped_key": base64.StdEncoding.EncodeToString(wrapped),
		"kdf_salt":    base64.StdEncoding.EncodeToString(salt),
	})
	if err != nil {
		return nil, err
	}
	resp, data, err := c.raw("PUT", "/v1/backup-key", accessToken, "application/json", nil, body, maxJSONBody)
	if err != nil {
		return nil, err
	}
	switch {
	case resp.StatusCode == http.StatusConflict:
		var w backupKeyWire
		if err := json.Unmarshal(data, &w); err != nil || w.KeyID == "" {
			return nil, apiErr(resp.StatusCode, data)
		}
		return w.decode()
	case resp.StatusCode < 200 || resp.StatusCode > 299:
		return nil, apiErr(resp.StatusCode, data)
	}
	var out struct {
		KeyID string `json:"key_id"`
	}
	if err := json.Unmarshal(data, &out); err != nil || out.KeyID == "" {
		return nil, fmt.Errorf("decode /v1/backup-key response")
	}
	return &BackupKey{KeyID: out.KeyID, Wrapped: wrapped, Salt: salt}, nil
}

// UploadBackup stores an encrypted blob for a machine and returns its
// generation. Non-ASCII characters in label are replaced.
func (c *Client) UploadBackup(accessToken, machine, keyID, label string, blob []byte) (int, error) {
	hdr := map[string]string{"x-key-id": keyID, "x-label": asciiHeader(label)}
	resp, data, err := c.raw("PUT", "/v1/backups/"+url.PathEscape(machine), accessToken, "application/octet-stream", hdr, blob, maxJSONBody)
	if err != nil {
		return 0, err
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return 0, apiErr(resp.StatusCode, data)
	}
	var out struct {
		Generation int `json:"generation"`
	}
	if err := json.Unmarshal(data, &out); err != nil {
		return 0, fmt.Errorf("decode backup upload response: %w", err)
	}
	return out.Generation, nil
}

// ListBackups lists the account's backups, one per machine.
func (c *Client) ListBackups(accessToken string) ([]BackupInfo, error) {
	var out struct {
		Backups []BackupInfo `json:"backups"`
	}
	if err := c.getJSON("/v1/backups", accessToken, &out); err != nil {
		return nil, err
	}
	return out.Backups, nil
}

// DownloadBackup fetches a machine's blob; gen may be empty for the latest.
func (c *Client) DownloadBackup(accessToken, machine, gen string) (blob []byte, keyID, label string, stale bool, err error) {
	path := "/v1/backups/" + url.PathEscape(machine)
	if gen != "" {
		path += "?gen=" + url.QueryEscape(gen)
	}
	resp, data, err := c.raw("GET", path, accessToken, "", nil, nil, maxBackupBody)
	if err != nil {
		return nil, "", "", false, err
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return nil, "", "", false, apiErr(resp.StatusCode, data)
	}
	return data, resp.Header.Get("x-key-id"), resp.Header.Get("x-label"), resp.Header.Get("x-stale") == "true", nil
}

// getJSON is a GET whose JSON reply is read through raw, so an oversized
// body is an explicit error rather than silent truncation.
func (c *Client) getJSON(path, bearer string, out any) error {
	resp, data, err := c.raw("GET", path, bearer, "", nil, nil, maxJSONBody)
	if err != nil {
		return err
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return apiErr(resp.StatusCode, data)
	}
	if err := json.Unmarshal(data, out); err != nil {
		return fmt.Errorf("decode %s response: %w", path, err)
	}
	return nil
}

func asciiHeader(s string) string {
	return strings.Map(func(r rune) rune {
		if r < 0x20 || r > 0x7e {
			return '?'
		}
		return r
	}, s)
}

func apiErr(status int, data []byte) *APIError {
	var env struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	_ = json.Unmarshal(data, &env)
	return &APIError{Status: status, Code: env.Error.Code}
}

// raw performs a request with an arbitrary body and returns the response and
// its (size-capped) body without interpreting the status.
func (c *Client) raw(method, path, bearer, contentType string, headers map[string]string, body []byte, limit int64) (*http.Response, []byte, error) {
	var rdr io.Reader
	if body != nil {
		rdr = bytes.NewReader(body)
	}
	req, err := http.NewRequest(method, strings.TrimRight(c.BaseURL, "/")+path, rdr)
	if err != nil {
		return nil, nil, err
	}
	if contentType != "" && body != nil {
		req.Header.Set("Content-Type", contentType)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	hc := c.HTTP
	if hc == nil {
		hc = http.DefaultClient
	}
	resp, err := hc.Do(req)
	if err != nil {
		return nil, nil, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, nil, err
	}
	if int64(len(data)) > limit {
		return nil, nil, fmt.Errorf("accounts service response exceeds the %d-byte limit", limit)
	}
	return resp, data, nil
}
