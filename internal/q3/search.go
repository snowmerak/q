package q3

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/snowmerak/q/v3/internal/q3/garu"
)

type Document struct {
	ID      string
	Kind    string
	Scope   string
	Source  string
	Offset  int
	Text    string
	Indexed string
}

func chunks(kind, scope, source, text string) []Document {
	var docs []Document
	r := []rune(text)
	for start := 0; start < len(r); {
		end := min(start+2048, len(r))
		if end < len(r) {
			for i := end; i > start+1024; i-- {
				if r[i-1] == '\n' || r[i-1] == '.' {
					end = i
					break
				}
			}
		}
		docs = append(docs, Document{Kind: kind, Scope: scope, Source: source, Offset: start, Text: string(r[start:end])})
		start = end
	}
	return docs
}

type object = map[string]any
type Embed func(context.Context, string, bool) ([]float32, error)

type SearchConfig struct {
	Driver, URL, Index, Token, GaruDir, Model string
	Dimensions                                int
	Embed                                     Embed
}

type Search struct {
	cfg       SearchConfig
	client    *http.Client
	tokenizer *garu.Tokenizer
	name      string
}

func OpenIndex(ctx context.Context, c SearchConfig) (*Search, error) {
	u, err := url.Parse(c.URL)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return nil, errors.New("invalid Q3_SEARCH_URL")
	}
	if c.Index == "" {
		c.Index = "q3"
	}
	if !regexp.MustCompile("^[a-z][a-z0-9_-]{0,62}$").MatchString(c.Index) {
		return nil, errors.New("invalid Q3_SEARCH_INDEX")
	}
	if c.Dimensions < 0 || (c.Dimensions > 0) != (c.Embed != nil) {
		return nil, errors.New("embedding dimensions and encoder must be configured together")
	}
	s := &Search{cfg: c, client: &http.Client{Timeout: 30 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
	digest := sha256.Sum256([]byte(fmt.Sprintf("%s:%d", c.Model, c.Dimensions)))
	s.name = fmt.Sprintf("%s_v1_%x", c.Index, digest[:6])
	switch c.Driver {
	case "qdrant":
		s.tokenizer, err = garu.New(ctx, filepath.Clean(c.GaruDir))
		if err != nil {
			return nil, fmt.Errorf("loading Garu: %w", err)
		}
	case "opensearch":
	default:
		return nil, fmt.Errorf("unknown search driver %q", c.Driver)
	}
	if err = s.ensure(ctx); err != nil {
		s.Close()
		return nil, err
	}
	return s, nil
}
func (s *Search) Close() {
	if s.tokenizer != nil {
		_ = s.tokenizer.Close()
	}
	s.client.CloseIdleConnections()
}

func (s *Search) request(ctx context.Context, method, path string, body, out any) (int, error) {
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			return 0, err
		}
	}
	r, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(s.cfg.URL, "/")+path, &buf)
	if err != nil {
		return 0, err
	}
	r.Header.Set("Content-Type", "application/json")
	if s.cfg.Token != "" {
		if s.cfg.Driver == "qdrant" {
			r.Header.Set("api-key", s.cfg.Token)
		} else {
			r.Header.Set("Authorization", "Bearer "+s.cfg.Token)
		}
	}
	res, err := s.client.Do(r)
	if err != nil {
		return 0, err
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode/100 != 2 {
		return res.StatusCode, fmt.Errorf("%s %s %s: %s", s.cfg.Driver, method, path, res.Status)
	}
	if out != nil {
		err = json.NewDecoder(io.LimitReader(res.Body, 4<<20)).Decode(out)
	} else {
		_, err = io.Copy(io.Discard, res.Body)
	}
	return res.StatusCode, err
}

func (s *Search) ensure(ctx context.Context) error {
	dim := s.cfg.Dimensions
	if s.cfg.Driver == "opensearch" {
		path := "/" + s.name
		if status, err := s.request(ctx, "HEAD", path, nil, nil); status != 404 {
			return err
		}
		props := object{"text": object{"type": "text"}}
		for _, k := range []string{"agent", "scope", "kind"} {
			props[k] = object{"type": "keyword"}
		}
		settings := object{}
		if dim > 0 {
			settings["index.knn"] = true
			props["dense"] = object{"type": "knn_vector", "dimension": dim, "method": object{"name": "hnsw", "engine": "lucene", "space_type": "cosinesimil"}}
		}
		_, err := s.request(ctx, "PUT", path, object{"settings": settings, "mappings": object{"properties": props}}, nil)
		return err
	}
	path := "/collections/" + s.name
	if status, err := s.request(ctx, "GET", path, nil, nil); status == 404 {
		vectors := object{}
		if dim > 0 {
			vectors["dense"] = object{"size": dim, "distance": "Cosine"}
		}
		if _, err = s.request(ctx, "PUT", path, object{"vectors": vectors}, nil); err != nil {
			return err
		}
	} else if err != nil {
		return err
	}
	for _, k := range []string{"agent", "scope", "kind", "ko_terms"} {
		var schema any = "keyword"
		if k == "ko_terms" {
			schema = object{"type": "text", "tokenizer": "whitespace", "lowercase": false, "min_token_len": 1, "scoring": true}
		}
		if _, err := s.request(ctx, "PUT", path+"/index?wait=true", object{"field_name": k, "field_schema": schema}, nil); err != nil {
			return err
		}
	}
	return nil
}

func (s *Search) vector(ctx context.Context, text string, query bool) ([]float32, error) {
	if s.cfg.Embed == nil {
		return nil, nil
	}
	v, err := s.cfg.Embed(ctx, text, query)
	if err != nil {
		return nil, err
	}
	if len(v) != s.cfg.Dimensions {
		return nil, fmt.Errorf("embedding dimensions %d, expected %d", len(v), s.cfg.Dimensions)
	}
	return v, nil
}

func (s *Search) Put(ctx context.Context, agent string, d Document) error {
	if agent == "" || d.Scope == "" || d.Kind == "" || uuid.Validate(d.ID) != nil {
		return errors.New("invalid index scope or document ID")
	}
	v, err := s.vector(ctx, d.Text, false)
	if err != nil {
		return err
	}
	fields := object{"agent": agent, "scope": d.Scope, "kind": d.Kind, "text": d.Text}
	if s.cfg.Driver == "opensearch" {
		if v != nil {
			fields["dense"] = v
		}
		_, err = s.request(ctx, "PUT", "/"+s.name+"/_doc/"+d.ID, fields, nil)
		return err
	}
	terms, err := s.tokenizer.Terms(ctx, d.Text)
	if err != nil {
		return err
	}
	fields["ko_terms"] = terms
	vectors := object{}
	if v != nil {
		vectors["dense"] = v
	}
	_, err = s.request(ctx, "PUT", "/collections/"+s.name+"/points?wait=true", object{"points": []object{{"id": d.ID, "payload": fields, "vector": vectors}}}, nil)
	return err
}

func (s *Search) Find(ctx context.Context, agent, scope, kind, text string, limit int) ([]string, error) {
	if agent == "" || scope == "" || kind == "" || strings.TrimSpace(text) == "" || limit < 1 || limit > 100 {
		return nil, errors.New("invalid query or scope")
	}
	v, err := s.vector(ctx, text, true)
	if err != nil {
		return nil, err
	}
	var branches [][]string
	depth := max(100, 8*limit)
	if s.cfg.Driver == "opensearch" {
		filters := []object{{"term": object{"agent": agent}}, {"terms": object{"scope": []string{"general", scope}}}, {"term": object{"kind": kind}}}
		qs := []object{{"bool": object{"filter": filters, "must": object{"match": object{"text": text}}}}}
		if v != nil {
			qs = append(qs, object{"knn": object{"dense": object{"k": depth, "vector": v, "filter": object{"bool": object{"filter": filters}}}}})
		}
		for _, q := range qs {
			var out struct {
				Hits struct {
					Hits []struct {
						ID string `json:"_id"`
					}
				}
			}
			if _, err = s.request(ctx, "POST", "/"+s.name+"/_search", object{"size": depth, "_source": false, "query": q}, &out); err != nil {
				return nil, err
			}
			var ids []string
			for _, h := range out.Hits.Hits {
				ids = append(ids, h.ID)
			}
			branches = append(branches, ids)
		}
	} else {
		terms, err := s.tokenizer.Terms(ctx, text)
		if err != nil {
			return nil, err
		}
		filters := object{"must": []object{{"key": "agent", "match": object{"value": agent}}, {"key": "scope", "match": object{"any": []string{"general", scope}}}, {"key": "kind", "match": object{"value": kind}}}}
		var qs []object
		if terms != "" {
			qs = append(qs, object{"using": "ko_terms", "query": object{"text": terms}})
		}
		if v != nil {
			qs = append(qs, object{"using": "dense", "query": v})
		}
		for _, q := range qs {
			q["limit"] = depth
			q["filter"] = filters
			var out struct {
				Result struct{ Points []struct{ ID string } }
			}
			if _, err = s.request(ctx, "POST", "/collections/"+s.name+"/points/query", q, &out); err != nil {
				return nil, err
			}
			var ids []string
			for _, h := range out.Result.Points {
				ids = append(ids, h.ID)
			}
			branches = append(branches, ids)
		}
	}
	return fuse(branches, limit), nil
}

func fuse(branches [][]string, limit int) []string {
	scores := map[string]float64{}
	var ids []string
	for _, list := range branches {
		for i, id := range list {
			if _, ok := scores[id]; !ok {
				ids = append(ids, id)
			}
			scores[id] += 1 / float64(61+i)
		}
	}
	slices.SortStableFunc(ids, func(a, b string) int {
		if scores[a] > scores[b] {
			return -1
		}
		if scores[a] < scores[b] {
			return 1
		}
		return strings.Compare(a, b)
	})
	return ids[:min(len(ids), limit)]
}
