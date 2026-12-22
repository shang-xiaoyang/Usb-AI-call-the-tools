package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io/ioutil"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

// Session 是一次对话，消息逐条追加写入 data/sessions/<id>.jsonl 并 fsync。
type Session struct {
	ID        string
	Title     string
	CreatedAt int64
	Messages  []ChatMessage
	path      string
}

type SessionSummary struct {
	ID           string `json:"id"`
	Title        string `json:"title"`
	CreatedAt    int64  `json:"createdAt"`
	UpdatedAt    int64  `json:"updatedAt"`
	MessageCount int    `json:"messageCount"`
}

type sessionMetaData struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	CreatedAt int64  `json:"createdAt"`
}

type sessionEnvelope struct {
	Type string      `json:"type"`
	Data interface{} `json:"data"`
}

type sessionEnvelopeRaw struct {
	Type string          `json:"type"`
	Data json.RawMessage `json:"data"`
}

type auditEntry struct {
	Time       string `json:"time"`
	Session    string `json:"session,omitempty"`
	Tool       string `json:"tool"`
	Args       string `json:"args,omitempty"`
	Decision   string `json:"decision"` // allowed | approved | denied | blocked | error | invalid
	Note       string `json:"note,omitempty"`
	DurationMs int64  `json:"durationMs,omitempty"`
}

var sessionIDRe = regexp.MustCompile(`^[A-Za-z0-9_-]{4,64}$`)

func (a *App) sessionsDir() string { return filepath.Join(a.home, "data", "sessions") }
func (a *App) reportsDir() string  { return filepath.Join(a.home, "data", "reports") }
func (a *App) auditPath() string   { return filepath.Join(a.home, "data", "audit.log") }

func (a *App) ensureDataDirs() error {
	for _, d := range []string{a.sessionsDir(), a.reportsDir(), a.attachmentsDir()} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return err
		}
	}
	return nil
}

func newSessionID() string {
	return time.Now().Format("20060102-150405") + "-" + randomHex(2)
}

func makeSessionTitle(text string) string {
	clean := strings.Join(strings.Fields(text), " ")
	r := []rune(clean)
	if len(r) == 0 {
		return "新对话"
	}
	if len(r) > 36 {
		return string(r[:36]) + "…"
	}
	return clean
}

// appendLineFile 以追加方式写入一行 JSON 并 fsync，尽量保证 U 盘突然拔出时最多丢最后一条。
func appendLineFile(path string, line []byte) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	buf := make([]byte, 0, len(line)+1)
	buf = append(buf, line...)
	buf = append(buf, '\n')
	if _, err := f.Write(buf); err != nil {
		return err
	}
	return f.Sync()
}

func (a *App) writeSessionLine(path string, env sessionEnvelope) error {
	data, err := json.Marshal(env)
	if err != nil {
		return err
	}
	return appendLineFile(path, data)
}

func (a *App) newSession(firstText string) (*Session, error) {
	if err := a.ensureDataDirs(); err != nil {
		return nil, err
	}
	id := newSessionID()
	now := nowMillis()
	s := &Session{
		ID:        id,
		Title:     makeSessionTitle(firstText),
		CreatedAt: now,
		path:      filepath.Join(a.sessionsDir(), id+".jsonl"),
	}
	meta := sessionMetaData{ID: id, Title: s.Title, CreatedAt: now}
	if err := a.writeSessionLine(s.path, sessionEnvelope{Type: "meta", Data: meta}); err != nil {
		return nil, fmt.Errorf("创建会话文件失败: %w", err)
	}
	return s, nil
}

func (a *App) loadSession(id string) (*Session, error) {
	if !sessionIDRe.MatchString(id) {
		return nil, errors.New("非法的会话 ID")
	}
	path := filepath.Join(a.sessionsDir(), id+".jsonl")
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	s := &Session{ID: id, Title: "", path: path}
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 16*1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var env sessionEnvelopeRaw
		if err := json.Unmarshal([]byte(line), &env); err != nil {
			// 可能是突然拔盘造成的半行，跳过
			continue
		}
		switch env.Type {
		case "meta":
			var meta sessionMetaData
			if json.Unmarshal(env.Data, &meta) == nil {
				if meta.ID != "" {
					s.ID = meta.ID
				}
				s.Title = meta.Title
				s.CreatedAt = meta.CreatedAt
			}
		case "message":
			var m ChatMessage
			if json.Unmarshal(env.Data, &m) == nil && m.Role != "" {
				s.Messages = append(s.Messages, m)
			}
		}
	}
	if s.Title == "" {
		for _, m := range s.Messages {
			if m.Role == "user" && strings.TrimSpace(m.Content) != "" {
				s.Title = makeSessionTitle(m.Content)
				break
			}
		}
	}
	if s.Title == "" {
		s.Title = "历史对话"
	}
	if s.CreatedAt == 0 {
		if st, err := os.Stat(path); err == nil {
			s.CreatedAt = timeToMillis(st.ModTime())
		}
	}
	return s, nil
}

func (a *App) appendMessage(s *Session, m ChatMessage) error {
	if m.TS == 0 {
		m.TS = nowMillis()
	}
	if err := a.writeSessionLine(s.path, sessionEnvelope{Type: "message", Data: m}); err != nil {
		return fmt.Errorf("写入会话到 U 盘失败: %w", err)
	}
	s.Messages = append(s.Messages, m)
	return nil
}

// writeSessionFile 原子重写整个会话 JSONL（编辑消息、重命名等需要改写历史时使用）。
func (a *App) writeSessionFile(s *Session) error {
	if strings.TrimSpace(s.ID) == "" {
		return errors.New("缺少会话 ID")
	}
	if s.path == "" {
		s.path = filepath.Join(a.sessionsDir(), s.ID+".jsonl")
	}
	if err := a.ensureDataDirs(); err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return fmt.Errorf("写入会话到 U 盘失败: %w", err)
	}
	w := bufio.NewWriter(f)
	cleanup := func() {
		_ = f.Close()
		_ = os.Remove(tmp)
	}
	writeEnv := func(typ string, data interface{}) error {
		b, err := json.Marshal(sessionEnvelope{Type: typ, Data: data})
		if err != nil {
			return err
		}
		if _, err := w.Write(b); err != nil {
			return err
		}
		return w.WriteByte('\n')
	}
	if err := writeEnv("meta", sessionMetaData{ID: s.ID, Title: s.Title, CreatedAt: s.CreatedAt}); err != nil {
		cleanup()
		return fmt.Errorf("写入会话到 U 盘失败: %w", err)
	}
	for _, m := range s.Messages {
		if err := writeEnv("message", m); err != nil {
			cleanup()
			return fmt.Errorf("写入会话到 U 盘失败: %w", err)
		}
	}
	if err := w.Flush(); err != nil {
		cleanup()
		return fmt.Errorf("写入会话到 U 盘失败: %w", err)
	}
	if err := f.Sync(); err != nil {
		cleanup()
		return fmt.Errorf("写入会话到 U 盘失败: %w", err)
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("写入会话到 U 盘失败: %w", err)
	}
	if err := os.Rename(tmp, s.path); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("写入会话到 U 盘失败: %w", err)
	}
	return nil
}

// truncateSession 删除从 keep 下标开始的消息并原子重写会话文件（用于编辑并重新发送）。
func (a *App) truncateSession(s *Session, keep int, newTitle string) error {
	if keep < 0 {
		keep = 0
	}
	if keep > len(s.Messages) {
		keep = len(s.Messages)
	}
	kept := make([]ChatMessage, keep)
	copy(kept, s.Messages[:keep])
	s.Messages = kept
	if newTitle != "" {
		s.Title = newTitle
	}
	return a.writeSessionFile(s)
}

func (a *App) renameSession(id, title string) (*Session, error) {
	s, err := a.loadSession(id)
	if err != nil {
		return nil, err
	}
	s.Title = title
	if err := a.writeSessionFile(s); err != nil {
		return nil, err
	}
	return s, nil
}

func (a *App) deleteSession(id string) error {
	if !sessionIDRe.MatchString(id) {
		return errors.New("非法的会话 ID")
	}
	if s, err := a.loadSession(id); err == nil {
		a.cleanupSessionAttachments(s.Messages)
	}
	return os.Remove(filepath.Join(a.sessionsDir(), id+".jsonl"))
}

func (a *App) listSessions() ([]SessionSummary, error) {
	entries, err := ioutil.ReadDir(a.sessionsDir())
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return []SessionSummary{}, nil
		}
		return nil, err
	}
	out := make([]SessionSummary, 0, len(entries))
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".jsonl") {
			continue
		}
		id := strings.TrimSuffix(e.Name(), ".jsonl")
		if !sessionIDRe.MatchString(id) {
			continue
		}
		path := filepath.Join(a.sessionsDir(), e.Name())
		summary := SessionSummary{ID: id, Title: "历史对话"}
		if st, err := os.Stat(path); err == nil {
			summary.UpdatedAt = timeToMillis(st.ModTime())
			summary.CreatedAt = summary.UpdatedAt
		}
		f, err := os.Open(path)
		if err != nil {
			continue
		}
		sc := bufio.NewScanner(f)
		sc.Buffer(make([]byte, 64*1024), 4*1024*1024)
		titleSet := false
		for sc.Scan() {
			line := strings.TrimSpace(sc.Text())
			if line == "" {
				continue
			}
			var env sessionEnvelopeRaw
			if json.Unmarshal([]byte(line), &env) != nil {
				continue
			}
			switch env.Type {
			case "meta":
				var meta sessionMetaData
				if json.Unmarshal(env.Data, &meta) == nil {
					if meta.Title != "" {
						summary.Title = meta.Title
						titleSet = true
					}
					if meta.CreatedAt > 0 {
						summary.CreatedAt = meta.CreatedAt
					}
				}
			case "message":
				summary.MessageCount++
				if !titleSet {
					var m ChatMessage
					if json.Unmarshal(env.Data, &m) == nil && m.Role == "user" && strings.TrimSpace(m.Content) != "" {
						summary.Title = makeSessionTitle(m.Content)
						titleSet = true
					}
				}
			}
		}
		f.Close()
		if summary.MessageCount == 0 {
			continue
		}
		out = append(out, summary)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].UpdatedAt == out[j].UpdatedAt {
			return out[i].ID > out[j].ID
		}
		return out[i].UpdatedAt > out[j].UpdatedAt
	})
	return out, nil
}

func (a *App) appendAudit(e auditEntry) {
	if e.Time == "" {
		e.Time = time.Now().Format(time.RFC3339)
	}
	data, err := json.Marshal(e)
	if err != nil {
		return
	}
	if err := a.ensureDataDirs(); err != nil {
		return
	}
	_ = appendLineFile(a.auditPath(), data)
}
