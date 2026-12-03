package knowledge

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

var (
	ErrSearchQueryRequired = errors.New("enter a search phrase")
	ErrSearchQueryTooLong = errors.New("search phrase must be 256 characters or fewer")
	ErrSearchTooManyTerms = errors.New("search phrase must contain no more than 8 distinct terms")
)

const (
	MaxKnowledgeSearchResults = 20
	DefaultKnowledgeSearchResults = 8
	MaxKnowledgeSearchCandidates = 1000
	MaxKnowledgeSearchBytes = int64(32 * 1024 * 1024)
	MaxKnowledgeExcerptBytes = 16 * 1024
	MaxKnowledgeExcerptRunes = 700
)

type KnowledgeSearchResult struct {
	ProjectID string `json:"projectId"`
	VaultID string `json:"vaultId"`
	VaultName string `json:"vaultName"`
	RelativePath string `json:"relativePath"`
	Heading string `json:"heading"`
	StartLine int `json:"startLine"`
	EndLine int `json:"endLine"`
	Excerpt string `json:"excerpt"`
}

type KnowledgeSearchResponse struct {
	Query string `json:"query"`
	Results []KnowledgeSearchResult `json:"results"`
	StaleEntries int `json:"staleEntries"`
	SearchedAt time.Time `json:"searchedAt"`
}

type knowledgeSearchCandidate struct {
	vaultID string
	vaultName string
	path string
	hash string
	heading string
	startLine int
	endLine int
	content string
	score int
}

func (s *Service) SearchProjectKnowledge(projectID, query string, limit int) (KnowledgeSearchResponse, error) {
	unlock := s.lockLifecycle()
	defer unlock()

	projectID = strings.TrimSpace(projectID)
	if _, err := s.projects.Get(projectID); err != nil {
		return KnowledgeSearchResponse{}, err
	}
	terms, err := normalizeSearchTerms(query)
	if err != nil {
		return KnowledgeSearchResponse{}, err
	}
	if limit <= 0 {
		limit = DefaultKnowledgeSearchResults
	}
	if limit > MaxKnowledgeSearchResults {
		limit = MaxKnowledgeSearchResults
	}

	associations, err := s.associations.ListForProject(projectID)
	if err != nil {
		return KnowledgeSearchResponse{}, err
	}
	candidates := make([]knowledgeSearchCandidate, 0)
	var scannedBytes int64
	scannedChunks := 0
	staleEntries := 0

	for _, association := range associations {
		if len(association.Scopes) == 0 {
			continue
		}
		vault, err := s.vaults.Verify(association.VaultID)
		if err != nil || vault.Status != "available" {
			// Fail closed for this Vault. Never fall back to cached note text.
			staleEntries++
			continue
		}
		rows, err := s.associations.db.Query(
			`SELECT f.relative_path,f.content_hash,f.schema_version,c.heading,c.start_line,c.end_line,c.content
			 FROM knowledge_index_files f
			 JOIN knowledge_index_chunks c
			   ON c.project_id=f.project_id AND c.vault_id=f.vault_id AND c.relative_path=f.relative_path
			 WHERE f.project_id=? AND f.vault_id=? AND f.status='indexed'`,
			projectID, association.VaultID)
		if err != nil {
			return KnowledgeSearchResponse{}, fmt.Errorf("read local Knowledge index: %w", err)
		}
		for rows.Next() {
			var item knowledgeSearchCandidate
			var schemaVersion int
			item.vaultID = vault.ID
			item.vaultName = vault.Name
			if err := rows.Scan(&item.path, &item.hash, &schemaVersion, &item.heading, &item.startLine, &item.endLine, &item.content); err != nil {
				_ = rows.Close()
				return KnowledgeSearchResponse{}, fmt.Errorf("read local Knowledge index entry: %w", err)
			}
			scannedChunks++
			scannedBytes += int64(len(item.content))
			if scannedChunks > MaxKnowledgeSearchCandidates || scannedBytes > MaxKnowledgeSearchBytes {
				_ = rows.Close()
				return KnowledgeSearchResponse{}, errors.New("the Project index exceeds the local search scan limit; narrow the Project's Vault scopes")
			}
			if schemaVersion != IndexSchemaVersion || !scopeAllows(item.path, association.Scopes) {
				staleEntries++
				continue
			}
			item.score = scoreSearchContent(item.content, item.heading, terms)
			if item.score == 0 {
				continue
			}
			candidates = append(candidates, item)
		}
		if err := rows.Err(); err != nil {
			_ = rows.Close()
			return KnowledgeSearchResponse{}, err
		}
		if err := rows.Close(); err != nil {
			return KnowledgeSearchResponse{}, err
		}
	}

	sort.SliceStable(candidates, func(i, j int) bool {
		if candidates[i].score != candidates[j].score {
			return candidates[i].score > candidates[j].score
		}
		if candidates[i].path != candidates[j].path {
			return strings.ToLower(candidates[i].path) < strings.ToLower(candidates[j].path)
		}
		return candidates[i].vaultID < candidates[j].vaultID
	})

	response := KnowledgeSearchResponse{
		Query: strings.TrimSpace(query),
		Results: make([]KnowledgeSearchResult, 0, limit),
		StaleEntries: staleEntries,
		SearchedAt: time.Now().UTC(),
	}
	var excerptBytes int
	for _, candidate := range candidates {
		if len(response.Results) >= limit || excerptBytes >= MaxKnowledgeExcerptBytes {
			break
		}
		association, err := s.associations.Get(projectID, candidate.vaultID)
		if err != nil || len(association.Scopes) == 0 || !scopeAllows(candidate.path, association.Scopes) {
			response.StaleEntries++
			continue
		}
		vault, err := s.vaults.Verify(candidate.vaultID)
		if err != nil || vault.Status != "available" {
			response.StaleEntries++
			continue
		}
		source, err := ReadMarkdown(vault.RootPath, candidate.path, association.Scopes)
		if err != nil {
			response.StaleEntries++
			continue
		}
		hash := sha256.Sum256(source)
		if hex.EncodeToString(hash[:]) != candidate.hash {
			response.StaleEntries++
			continue
		}
		excerpt, startLine, endLine := makeSearchExcerpt(string(source), terms)
		if excerpt == "" {
			continue
		}
		remaining := MaxKnowledgeExcerptBytes - excerptBytes
		if len(excerpt) > remaining {
			excerpt = truncateUTF8(excerpt, remaining)
		}
		if excerpt == "" {
			break
		}
		excerptBytes += len(excerpt)
		response.Results = append(response.Results, KnowledgeSearchResult{
			ProjectID: projectID,
			VaultID: candidate.vaultID,
			VaultName: candidate.vaultName,
			RelativePath: candidate.path,
			Heading: candidate.heading,
			StartLine: startLine,
			EndLine: endLine,
			Excerpt: excerpt,
		})
	}
	return response, nil
}

func normalizeSearchTerms(query string) ([]string, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, ErrSearchQueryRequired
	}
	if !utf8.ValidString(query) || utf8.RuneCountInString(query) > 256 {
		return nil, ErrSearchQueryTooLong
	}
	seen := make(map[string]struct{})
	terms := make([]string, 0, 8)
	for _, field := range strings.FieldsFunc(query, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsNumber(r) }) {
		term := strings.ToLower(field)
		if _, exists := seen[term]; exists {
			continue
		}
		seen[term] = struct{}{}
		terms = append(terms, term)
		if len(terms) > 8 {
			return nil, ErrSearchTooManyTerms
		}
	}
	if len(terms) == 0 {
		return nil, ErrSearchQueryRequired
	}
	return terms, nil
}

func scoreSearchContent(content, heading string, terms []string) int {
	lowerContent := strings.ToLower(content)
	lowerHeading := strings.ToLower(heading)
	score := 0
	for _, term := range terms {
		count := strings.Count(lowerContent, term)
		if count == 0 {
			return 0
		}
		score += count
		if strings.Contains(lowerHeading, term) {
			score += 5
		}
	}
	return score
}

func makeSearchExcerpt(content string, terms []string) (string, int, int) {
	lines := strings.Split(strings.ReplaceAll(content, "\r\n", "\n"), "\n")
	bestStart, bestEnd, bestMatches := -1, -1, 0
	for i := range lines {
		start := i - 1
		if start < 0 { start = 0 }
		end := i + 2
		if end > len(lines) { end = len(lines) }
		window := strings.ToLower(strings.Join(lines[start:end], "\n"))
		matches := 0
		for _, term := range terms {
			if strings.Contains(window, term) { matches++ }
		}
		if matches == len(terms) {
			bestStart, bestEnd, bestMatches = start, end, matches
			break
		}
		if matches > bestMatches {
			bestStart, bestEnd, bestMatches = start, end, matches
		}
	}
	if bestStart < 0 || bestMatches == 0 {
		return "", 0, 0
	}
	excerpt := strings.TrimSpace(strings.Join(lines[bestStart:bestEnd], "\n"))
	if utf8.RuneCountInString(excerpt) > MaxKnowledgeExcerptRunes {
		runes := []rune(excerpt)
		excerpt = "…" + string(runes[:MaxKnowledgeExcerptRunes-1])
	}
	return excerpt, bestStart + 1, bestEnd
}

func truncateUTF8(value string, maxBytes int) string {
	if maxBytes <= 0 {
		return ""
	}
	if len(value) <= maxBytes {
		return value
	}
	for len(value) > maxBytes {
		_, size := utf8.DecodeLastRuneInString(value)
		if size == 0 {
			return ""
		}
		value = value[:len(value)-size]
	}
	return strings.TrimSpace(value)
}

