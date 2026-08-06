package cloudinary

import (
	"bytes"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"time"
)

type Client struct {
	Cloud  string
	Key    string
	Secret string
	Preset string
	UploadDir string
}

type UploadResult struct {
	URL      string `json:"url"`
	Provider string `json:"provider"`
}

func (c *Client) Upload(filename string, r io.Reader, contentType string) (*UploadResult, error) {
	data, err := io.ReadAll(r)
	if err != nil {
		return nil, err
	}
	if len(data) > 8*1024*1024 {
		return nil, fmt.Errorf("max 8MB")
	}

	if c.Cloud != "" && (c.Preset != "" || (c.Key != "" && c.Secret != "")) {
		if url, err := c.uploadRemote(filename, data); err == nil && url != "" {
			return &UploadResult{URL: url, Provider: "cloudinary"}, nil
		}
	}

	if c.UploadDir == "" {
		c.UploadDir = "./uploads"
	}
	if err := os.MkdirAll(c.UploadDir, 0o755); err != nil {
		return nil, err
	}
	ext := filepath.Ext(filename)
	if ext == "" {
		ext = ".jpg"
	}
	name := fmt.Sprintf("product-%d%s", time.Now().UnixNano(), ext)
	path := filepath.Join(c.UploadDir, name)
	if err := os.WriteFile(path, data, 0o644); err != nil {
		return nil, err
	}
	return &UploadResult{URL: "/uploads/" + name, Provider: "local"}, nil
}

func (c *Client) uploadRemote(filename string, data []byte) (string, error) {
	var body bytes.Buffer
	w := multipart.NewWriter(&body)

	fw, err := w.CreateFormFile("file", filename)
	if err != nil {
		return "", err
	}
	if _, err := fw.Write(data); err != nil {
		return "", err
	}
	_ = w.WriteField("folder", "atelier/products")

	endpoint := fmt.Sprintf("https://api.cloudinary.com/v1_1/%s/image/upload", c.Cloud)

	if c.Preset != "" {
		_ = w.WriteField("upload_preset", c.Preset)
	} else {
		ts := strconv.FormatInt(time.Now().Unix(), 10)
		_ = w.WriteField("api_key", c.Key)
		_ = w.WriteField("timestamp", ts)
		// signature: sha1("folder=atelier/products&timestamp=TS" + secret)
		sigBase := "folder=atelier/products&timestamp=" + ts + c.Secret
		sum := sha1.Sum([]byte(sigBase))
		_ = w.WriteField("signature", hex.EncodeToString(sum[:]))
	}
	_ = w.Close()

	req, err := http.NewRequest(http.MethodPost, endpoint, &body)
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", w.FormDataContentType())

	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	if res.StatusCode >= 300 {
		return "", fmt.Errorf("cloudinary: %s", string(raw))
	}
	var parsed struct {
		SecureURL string `json:"secure_url"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return "", err
	}
	return parsed.SecureURL, nil
}
