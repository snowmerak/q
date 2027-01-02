package q3

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/snowmerak/q/v3/internal/workmedia"
	llm "github.com/snowmerak/q/v3/pkg/llm"
)

var errMediaSize = errors.New("첨부파일이 모델의 입력 한도를 넘습니다. 파일 크기나 길이, 개수를 줄여 다시 보내세요")

func mediaFolder(agent, session string) string { return filepath.Join("attachments", agent, session) }

func RemoveMedia(dir, agent, session string) error {
	if uuid.Validate(agent) != nil || uuid.Validate(session) != nil {
		return errors.New("invalid media owner")
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	return root.RemoveAll(mediaFolder(agent, session))
}

// The first rejected request is editable again. Once the assistant has
// produced a message, keep the normal recoverable turn and never replay tools.
func (l *Loop) SendMedia(ctx context.Context, input string, files []workmedia.File, refs []workmedia.Attachment) error {
	s := l.Session
	if l.ACP {
		return errors.New("ACP 연결에서는 첨부파일을 보낼 수 없습니다. 다른 모델을 선택하세요")
	}
	if s.Pending || len(files) == 0 || len(files) != len(refs) || uuid.Validate(s.ID) != nil || uuid.Validate(l.Agent.ID) != nil {
		return errors.New("invalid media turn")
	}
	root, err := os.OpenRoot(l.Dir)
	if err != nil {
		return err
	}
	defer root.Close()
	folder := mediaFolder(l.Agent.ID, s.ID)
	if err = root.MkdirAll(folder, 0700); err != nil {
		return err
	}
	var created []string
	defer func() {
		for _, name := range created {
			_ = root.Remove(name)
		}
		if len(created) > 0 {
			_ = root.Remove(folder)
		} // Only if empty.
	}()
	for i, ref := range refs {
		if uuid.Validate(ref.ID) != nil || ref.Size != len(files[i].Data) {
			return errors.New("invalid attachment")
		}
		name := filepath.Join(folder, ref.ID)
		f, err := root.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err != nil {
			return err
		}
		created = append(created, name)
		_, err = f.Write(files[i].Data)
		if err = errors.Join(err, f.Close()); err != nil {
			return err
		}
		files[i].Data = nil
	}
	before, err := json.Marshal(s)
	if err != nil {
		return err
	}
	at := len(s.History)
	if s.Attachments == nil {
		s.Attachments = make(map[int][]workmedia.Attachment)
	}
	s.Attachments[at] = refs
	err = l.Turn(ctx, input)
	if err == nil || len(s.History) > at+1 {
		created = nil
		return err
	}
	var old Session
	if restore := json.Unmarshal(before, &old); restore != nil {
		created = nil
		return errors.Join(err, restore)
	}
	old.Usage = s.Usage
	*s = old
	source := fmt.Sprintf("%s/%d/user", s.ID, at+1)
	for id, d := range l.Agent.Docs {
		if d.Kind == "archive" && d.Source == source {
			delete(l.Agent.Docs, id)
		}
	}
	if save := l.State.Save(); save != nil {
		created = nil
		return errors.Join(err, save)
	}
	return err
}

// Mark only the selected history rows, before inserting synthetic nudges.
// Local markers carry no bytes and must never reach a provider.
func (s *Session) markMedia(m *llm.Message, at int) {
	if len(s.Attachments[at]) == 0 || m.Role != llm.RoleUser {
		return
	}
	m.ContentParts = []llm.MessageContentPart{{"type": "q3_media", "at": at}}
	if m.Content != "" {
		m.ContentParts = append(m.ContentParts, llm.MessageContentPart{"type": "text", "text": m.Content})
	}
}

func mediaAt(m llm.Message) (int, bool) {
	if len(m.ContentParts) == 0 || m.ContentParts[0]["type"] != "q3_media" {
		return 0, false
	}
	at, ok := m.ContentParts[0]["at"].(int)
	return at, ok
}

func hasMedia(messages []llm.Message) bool {
	for _, m := range messages {
		if _, ok := mediaAt(m); ok {
			return true
		}
	}
	return false
}

// Hydrate only a private wire copy after budgeting, hints and recall. No
// encoded bytes can enter estimates, archives, checkpoints or reflection.
func (l *Loop) wireMedia(req llm.ChatRequest) (llm.ChatRequest, error) {
	if !hasMedia(req.Messages) {
		return req, nil
	}
	if l.ACP {
		return req, errors.New("ACP 연결에서는 첨부파일을 보낼 수 없습니다. 다른 모델을 선택하세요")
	}
	s := l.Session
	root, err := os.OpenRoot(l.Dir)
	if err != nil {
		return req, err
	}
	defer root.Close()
	req.Messages = slices.Clone(req.Messages)
	remaining := workmedia.MaxUpload
	for i, m := range req.Messages {
		at, ok := mediaAt(m)
		if !ok {
			continue
		}
		refs := s.Attachments[at]
		if len(refs) == 0 {
			return req, errors.New("첨부파일 정보를 찾을 수 없습니다")
		}
		m.ContentParts = slices.Clone(m.ContentParts[1:])
		m.Content = ""
		for _, ref := range refs {
			if uuid.Validate(ref.ID) != nil || ref.Size <= 0 || ref.Size > workmedia.MaxUpload {
				return req, errors.New("invalid attachment")
			}
			remaining -= ref.Size
			if remaining < 0 {
				return req, errContextLimit
			}
			data, err := root.ReadFile(filepath.Join(mediaFolder(l.Agent.ID, s.ID), ref.ID))
			if err != nil || len(data) != ref.Size {
				return req, fmt.Errorf("저장된 첨부파일을 읽을 수 없습니다 · %s", ref.Name)
			}
			encoded := base64.StdEncoding.EncodeToString(data)
			var part llm.MessageContentPart
			if strings.HasPrefix(ref.MIME, "audio/") {
				format := strings.TrimPrefix(ref.MIME, "audio/")
				if format == "mpeg" {
					format = "mp3"
				}
				part = llm.MessageContentPart{"type": "input_audio", "input_audio": map[string]any{"format": format, "data": encoded}}
			} else {
				kind := "image_url"
				if strings.HasPrefix(ref.MIME, "video/") {
					kind = "video_url"
				}
				part = llm.MessageContentPart{"type": kind, kind: map[string]any{"url": "data:" + ref.MIME + ";base64," + encoded}}
			}
			m.ContentParts = append(m.ContentParts, part)
		}
		req.Messages[i] = m
	}
	return req, nil
}
