package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io/ioutil"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf8"
)

const (
	maxAttachmentsPerMessage = 5
	maxAttachmentImageBytes  = 8 << 20
	maxAttachmentTextBytes   = 1 << 20
	maxAttachmentTotalBytes  = 20 << 20
	maxAttachmentPromptBytes = 120000
)

var attachmentIDRe = regexp.MustCompile(`^att_[a-f0-9]{16}$`)

// Attachment 是用户消息附带的图片或文本文件元数据。
// Data 只在运行时加载用于请求模型，不写入会话文件/元数据文件。
type Attachment struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Mime string `json:"mime"`
	Size int64  `json:"size"`
	Kind string `json:"kind"` // image | text
	Data []byte `json:"-"`
}

// ChatAttachmentRequest 是前端 /api/chat 提交的附件；新附件带 base64 data，
// 编辑消息时可直接复用已有附件 ID。
type ChatAttachmentRequest struct {
	ID   string `json:"id,omitempty"`
	Name string `json:"name"`
	Mime string `json:"mime"`
	Data string `json:"data,omitempty"`
}

var attachmentMimeByExt = map[string]string{
	".png":        "image/png",
	".jpg":        "image/jpeg",
	".jpeg":       "image/jpeg",
	".gif":        "image/gif",
	".webp":       "image/webp",
	".txt":        "text/plain",
	".md":         "text/markdown",
	".markdown":   "text/markdown",
	".log":        "text/plain",
	".json":       "application/json",
	".yaml":       "application/yaml",
	".yml":        "application/yaml",
	".xml":        "application/xml",
	".csv":        "text/csv",
	".tsv":        "text/tab-separated-values",
	".ini":        "text/plain",
	".conf":       "text/plain",
	".cfg":        "text/plain",
	".sh":         "text/x-shellscript",
	".bash":       "text/x-shellscript",
	".zsh":        "text/x-shellscript",
	".py":         "text/x-python",
	".js":         "text/javascript",
	".ts":         "text/typescript",
	".tsx":        "text/typescript",
	".jsx":        "text/javascript",
	".go":         "text/x-go",
	".java":       "text/x-java-source",
	".c":          "text/x-c",
	".h":          "text/x-c",
	".cpp":        "text/x-c++",
	".hpp":        "text/x-c++",
	".cs":         "text/x-csharp",
	".php":        "text/x-php",
	".rb":         "text/x-ruby",
	".rs":         "text/x-rust",
	".sql":        "application/sql",
	".html":       "text/html",
	".htm":        "text/html",
	".css":        "text/css",
	".toml":       "application/toml",
	".properties": "text/plain",
	".env":        "text/plain",
	".service":    "text/plain",
	".desktop":    "text/plain",
}

func (a *App) attachmentsDir() string {
	return filepath.Join(a.home, "data", "attachments")
}

func (a *App) attachmentPath(id string) string {
	return filepath.Join(a.attachmentsDir(), id)
}

func (a *App) attachmentMetaPath(id string) string {
	return filepath.Join(a.attachmentsDir(), id+".json")
}

func sanitizeAttachmentName(name string) string {
	name = strings.Replace(name, "\\", "/", -1)
	name = path.Base(strings.TrimSpace(name))
	name = strings.Trim(name, ".")
	if name == "" || name == "/" {
		return "attachment"
	}
	runes := []rune(name)
	if len(runes) > 120 {
		name = string(runes[:120])
	}
	return name
}

func isImageMime(mime string) bool {
	switch mime {
	case "image/png", "image/jpeg", "image/gif", "image/webp":
		return true
	}
	return false
}

func isTextMime(mime string) bool {
	if strings.HasPrefix(mime, "text/") {
		return true
	}
	switch mime {
	case "application/json", "application/xml", "application/yaml", "application/x-yaml",
		"application/toml", "application/sql", "application/javascript", "application/x-sh":
		return true
	}
	return false
}

func classifyAttachment(name, declaredMime string, data []byte) (mime string, kind string, err error) {
	ext := strings.ToLower(filepath.Ext(name))
	mime = strings.ToLower(strings.TrimSpace(strings.Split(declaredMime, ";")[0]))
	if extMime, ok := attachmentMimeByExt[ext]; ok {
		// 浏览器给出的通用 MIME（空/octet-stream）或明显不一致时，以扩展名为主
		if mime == "" || mime == "application/octet-stream" || !strings.HasPrefix(mime, strings.Split(extMime, "/")[0]) {
			mime = extMime
		}
	}
	if mime == "" || mime == "application/octet-stream" {
		if extMime, ok := attachmentMimeByExt[ext]; ok {
			mime = extMime
		} else {
			mime = http.DetectContentType(data)
			if i := strings.Index(mime, ";"); i >= 0 {
				mime = strings.TrimSpace(mime[:i])
			}
		}
	}
	if mime == "image/jpg" {
		mime = "image/jpeg"
	}
	if strings.HasPrefix(mime, "image/") {
		if !isImageMime(mime) {
			return "", "", fmt.Errorf("暂不支持该图片格式：%s（支持 PNG/JPG/GIF/WEBP）", mime)
		}
		if len(data) > maxAttachmentImageBytes {
			return "", "", fmt.Errorf("图片「%s」超过大小限制（最大 %d MB）", name, maxAttachmentImageBytes/(1<<20))
		}
		return mime, "image", nil
	}
	if isTextMime(mime) || (mime == "application/octet-stream" || mime == "") {
		if bytes.IndexByte(data, 0) >= 0 || !utf8.Valid(data) {
			if mime == "application/octet-stream" || mime == "" {
				return "", "", errors.New("暂不支持该二进制文件（仅支持常见图片和文本/代码/日志文件）")
			}
			return "", "", fmt.Errorf("文件「%s」不是有效的 UTF-8 文本", name)
		}
		if !isTextMime(mime) {
			mime = "text/plain"
		}
		if len(data) > maxAttachmentTextBytes {
			return "", "", fmt.Errorf("文本文件「%s」超过大小限制（最大 %d KB）", name, maxAttachmentTextBytes/1024)
		}
		return mime, "text", nil
	}
	return "", "", fmt.Errorf("暂不支持该文件类型：%s（目前支持常见图片和文本/代码/日志文件）", mime)
}

func writeFileAtomic(path string, data []byte, perm os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".tmp"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, perm)
	if err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

func (a *App) loadAttachmentMeta(id string) (Attachment, error) {
	if !attachmentIDRe.MatchString(id) {
		return Attachment{}, errors.New("非法的附件 ID")
	}
	raw, err := ioutil.ReadFile(a.attachmentMetaPath(id))
	if err != nil {
		return Attachment{}, err
	}
	var att Attachment
	if err := json.Unmarshal(raw, &att); err != nil {
		return Attachment{}, err
	}
	att.ID = id
	att.Data = nil
	if att.Kind != "image" && att.Kind != "text" {
		return Attachment{}, errors.New("附件元数据无效")
	}
	if _, err := os.Stat(a.attachmentPath(id)); err != nil {
		return Attachment{}, err
	}
	return att, nil
}

func (a *App) storeAttachment(name, declaredMime string, data []byte) (Attachment, error) {
	name = sanitizeAttachmentName(name)
	if len(data) == 0 {
		return Attachment{}, fmt.Errorf("附件「%s」是空文件", name)
	}
	mime, kind, err := classifyAttachment(name, declaredMime, data)
	if err != nil {
		return Attachment{}, err
	}
	id := "att_" + randomHex(8)
	for i := 0; i < 5; i++ {
		if _, err := os.Stat(a.attachmentPath(id)); errors.Is(err, os.ErrNotExist) {
			break
		}
		id = "att_" + randomHex(8)
	}
	att := Attachment{ID: id, Name: name, Mime: mime, Size: int64(len(data)), Kind: kind}
	if err := writeFileAtomic(a.attachmentPath(id), data, 0o600); err != nil {
		return Attachment{}, fmt.Errorf("保存附件失败：%w", err)
	}
	meta, err := json.Marshal(att)
	if err != nil {
		_ = os.Remove(a.attachmentPath(id))
		return Attachment{}, err
	}
	if err := writeFileAtomic(a.attachmentMetaPath(id), meta, 0o600); err != nil {
		_ = os.Remove(a.attachmentPath(id))
		return Attachment{}, fmt.Errorf("保存附件元数据失败：%w", err)
	}
	return att, nil
}

// resolveAttachments 校验并保存新附件，或复用已有附件 ID。
func (a *App) resolveAttachments(reqs []ChatAttachmentRequest) ([]Attachment, error) {
	if len(reqs) > maxAttachmentsPerMessage {
		return nil, fmt.Errorf("一次最多添加 %d 个附件", maxAttachmentsPerMessage)
	}
	out := make([]Attachment, 0, len(reqs))
	var total int64
	for _, req := range reqs {
		name := sanitizeAttachmentName(req.Name)
		rawData := strings.TrimSpace(req.Data)
		if rawData != "" {
			mime := req.Mime
			if strings.HasPrefix(rawData, "data:") {
				if idx := strings.Index(rawData, ","); idx >= 0 {
					meta := rawData[5:idx]
					if mime == "" {
						mime = strings.Split(meta, ";")[0]
					}
					rawData = rawData[idx+1:]
				}
			}
			data, err := base64.StdEncoding.DecodeString(rawData)
			if err != nil {
				return nil, fmt.Errorf("附件「%s」不是有效的 base64 数据", name)
			}
			total += int64(len(data))
			if total > maxAttachmentTotalBytes {
				return nil, fmt.Errorf("附件总大小超过限制（最大 %d MB）", maxAttachmentTotalBytes/(1<<20))
			}
			att, err := a.storeAttachment(name, mime, data)
			if err != nil {
				return nil, err
			}
			out = append(out, att)
			continue
		}
		id := strings.TrimSpace(req.ID)
		if id == "" {
			return nil, fmt.Errorf("附件「%s」缺少内容", name)
		}
		att, err := a.loadAttachmentMeta(id)
		if err != nil {
			return nil, fmt.Errorf("附件「%s」不存在或已失效", name)
		}
		total += att.Size
		if total > maxAttachmentTotalBytes {
			return nil, fmt.Errorf("附件总大小超过限制（最大 %d MB）", maxAttachmentTotalBytes/(1<<20))
		}
		out = append(out, att)
	}
	return out, nil
}

// hydrateAttachments 在发送给模型前把附件内容读入内存；文本附件过长时截断。
func (a *App) hydrateAttachments(msgs []ChatMessage) []ChatMessage {
	if a == nil {
		return msgs
	}
	out := make([]ChatMessage, len(msgs))
	copy(out, msgs)
	for i := range out {
		if len(out[i].Attachments) == 0 {
			continue
		}
		atts := make([]Attachment, len(out[i].Attachments))
		copy(atts, out[i].Attachments)
		for j := range atts {
			if len(atts[j].Data) > 0 || atts[j].ID == "" {
				continue
			}
			data, err := ioutil.ReadFile(a.attachmentPath(atts[j].ID))
			if err != nil {
				continue
			}
			if atts[j].Kind == "text" && len(data) > maxAttachmentPromptBytes {
				data = []byte(truncateUTF8Bytes(string(data), maxAttachmentPromptBytes))
			}
			atts[j].Data = data
		}
		out[i].Attachments = atts
	}
	return out
}

func (a *App) cleanupAttachment(att Attachment) {
	if !attachmentIDRe.MatchString(att.ID) {
		return
	}
	_ = os.Remove(a.attachmentPath(att.ID))
	_ = os.Remove(a.attachmentMetaPath(att.ID))
}

func (a *App) cleanupSessionAttachments(msgs []ChatMessage) {
	for _, m := range msgs {
		for _, att := range m.Attachments {
			a.cleanupAttachment(att)
		}
	}
}

func (a *App) handleAttachment(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	id := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/attachments/"), "/")
	if !attachmentIDRe.MatchString(id) {
		http.NotFound(w, r)
		return
	}
	meta, err := a.loadAttachmentMeta(id)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	data, err := ioutil.ReadFile(a.attachmentPath(id))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", meta.Mime)
	w.Header().Set("Content-Length", fmt.Sprintf("%d", len(data)))
	w.Header().Set("Content-Disposition", "inline")
	w.Header().Set("Cache-Control", "private, max-age=3600")
	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		_, _ = w.Write(data)
	}
}
