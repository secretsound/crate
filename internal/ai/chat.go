package ai

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/crate-docs/crate/internal/search"
	"github.com/crate-docs/crate/internal/store"
)

// ChatResult is the answer to one archive question.
type ChatResult struct {
	ConversationID string     `json:"conversationId"`
	Answer         string     `json:"answer"`
	Citations      []Citation `json:"citations"`
}

// Chat answers message using only retrieved chunks and stores the turn.
func (s *Service) Chat(ctx context.Context, userID, conversationID, message string) (ChatResult, error) {
	message = strings.TrimSpace(message)
	if message == "" {
		return ChatResult{}, errors.New("message is required")
	}
	if len([]rune(message)) > 8000 {
		return ChatResult{}, errors.New("message is too long")
	}
	var history []Message
	if conversationID != "" {
		owner, err := s.st.ConversationOwner(ctx, conversationID)
		if errors.Is(err, store.ErrNotFound) || (err == nil && owner != userID) {
			return ChatResult{}, store.ErrNotFound
		}
		if err != nil {
			return ChatResult{}, err
		}
		msgs, err := s.st.RecentChatMessages(ctx, conversationID, 8)
		if err != nil {
			return ChatResult{}, err
		}
		for _, m := range msgs {
			history = append(history, Message{Role: m.Role, Content: m.Content})
		}
	}
	excerpts, err := s.retrieve(ctx, message)
	if err != nil {
		return ChatResult{}, err
	}
	p, _, err := s.chatter(ctx)
	if err != nil {
		return ChatResult{}, err
	}
	prompt := BuildChatPrompt(message, history, excerpts)
	answer, err := p.Complete(ctx, prompt)
	if err != nil {
		return ChatResult{}, err
	}
	answer = strings.TrimSpace(answer)
	if answer == "" {
		answer = "I cannot tell from the archive."
	}
	cites := citationsOf(excerpts)
	if cites == nil {
		cites = []Citation{}
	}
	if conversationID == "" {
		title := clip(message, 80)
		conversationID, err = s.st.CreateConversation(ctx, userID, title)
		if err != nil {
			return ChatResult{}, err
		}
	}
	rawCites, _ := json.Marshal(cites)
	if err := s.st.AddChatMessage(ctx, conversationID, "user", message, []byte("[]")); err != nil {
		return ChatResult{}, err
	}
	if err := s.st.AddChatMessage(ctx, conversationID, "assistant", answer, rawCites); err != nil {
		return ChatResult{}, err
	}
	return ChatResult{ConversationID: conversationID, Answer: answer, Citations: cites}, nil
}

// chatMinScore drops chunks that are not actually similar to the question.
const chatMinScore = 0.2

func (s *Service) retrieve(ctx context.Context, question string) ([]Excerpt, error) {
	if p, model, err := s.embedder(ctx); err == nil {
		vecs, err := p.Embed(ctx, model, []string{question})
		if err == nil && len(vecs) > 0 && len(vecs[0]) > 0 {
			chunks, err := s.similarChunks(ctx, vecs[0], 8)
			if err == nil {
				var kept []store.ChunkHit
				for _, c := range chunks {
					if c.Score >= chatMinScore {
						kept = append(kept, c)
					}
				}
				if len(kept) > 0 {
					return s.excerptsFromChunks(ctx, kept)
				}
			}
		}
	}
	hits, _, err := s.st.Search.Search(ctx, store.SearchParams{Query: search.Parse(question), Limit: 6})
	if err != nil {
		return nil, err
	}
	var out []Excerpt
	for _, h := range hits {
		if h.Document == nil || h.Document.ExcludeFromAI || h.Document.DeletedAt != nil {
			continue
		}
		text, err := s.st.GetDocumentContent(ctx, h.Document.ID)
		if err != nil {
			continue
		}
		text = clip(text, 800)
		if strings.TrimSpace(text) == "" {
			continue
		}
		out = append(out, Excerpt{DocumentID: h.Document.ID, Title: h.Document.Title, Text: text})
	}
	return out, nil
}

func (s *Service) excerptsFromChunks(ctx context.Context, chunks []store.ChunkHit) ([]Excerpt, error) {
	ids := make([]string, 0, len(chunks))
	seen := map[string]bool{}
	for _, c := range chunks {
		if !seen[c.DocumentID] {
			seen[c.DocumentID] = true
			ids = append(ids, c.DocumentID)
		}
	}
	docs, err := s.st.GetDocumentsByIDs(ctx, ids)
	if err != nil {
		return nil, err
	}
	titles := map[string]string{}
	for _, d := range docs {
		if d.ExcludeFromAI || d.DeletedAt != nil {
			continue
		}
		titles[d.ID] = d.Title
	}
	var out []Excerpt
	for _, c := range chunks {
		title, ok := titles[c.DocumentID]
		if !ok {
			continue
		}
		out = append(out, Excerpt{DocumentID: c.DocumentID, Title: title, Page: c.Page, Text: c.Content})
	}
	return out, nil
}
