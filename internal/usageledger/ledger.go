package usageledger

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sort"
	"sync"
	"time"

	"github.com/xBukoPie/Agent-Hub/internal/executionpolicy"
)

var (
	ErrInvalidRecord = errors.New("invalid usage record")
	ErrDuplicateID = errors.New("usage record ID already exists")
	ErrInvalidWindow = errors.New("invalid usage time window")
	ErrIncompatibleCostUnit = errors.New("usage contains incompatible cost units")
	ErrClosed = errors.New("usage ledger is closed")
)

type Source string

const (
	SourceEstimate Source = "estimate"
	SourceActual Source = "actual"
)

const (
	OutcomeSuccess = "success"
	OutcomeFailure = "failure"
)

type Cost struct {
	Amount float64 `json:"amount"`
	Unit string `json:"unit"`
}

// Record is an append-only usage event. An actual event may supersede its
// earlier estimate so the same operation is not counted twice.
type Record struct {
	ID string `json:"id"`
	SupersedesID string `json:"supersedesId,omitempty"`
	OccurredAt time.Time `json:"occurredAt"`
	ProviderID string `json:"providerId"`
	ModelID string `json:"modelId,omitempty"`
	Operation string `json:"operation"`
	Source Source `json:"source"`
	Requests int64 `json:"requests,omitempty"`
	InputTokens int64 `json:"inputTokens,omitempty"`
	OutputTokens int64 `json:"outputTokens,omitempty"`
	Images int64 `json:"images,omitempty"`
	AudioSeconds float64 `json:"audioSeconds,omitempty"`
	VideoSeconds float64 `json:"videoSeconds,omitempty"`
	ComputeMillis int64 `json:"computeMillis,omitempty"`
	Credits float64 `json:"credits,omitempty"`
	CreditUnit string `json:"creditUnit,omitempty"`
	Cost *Cost `json:"cost,omitempty"`
	ExternalProvider bool `json:"externalProvider,omitempty"`
	ExternalData bool `json:"externalData,omitempty"`
	// Outcome and LatencyMillis are populated only for completed user-requested
	// generations. Older ledger entries remain valid with an empty Outcome.
	Outcome string `json:"outcome,omitempty"`
	LatencyMillis float64 `json:"latencyMillis,omitempty"`
}

func (r Record) Validate() error {
	if strings.TrimSpace(r.ID) == "" || strings.TrimSpace(r.ProviderID) == "" ||
		strings.TrimSpace(r.Operation) == "" || r.OccurredAt.IsZero() {
		return ErrInvalidRecord
	}
	if r.Source != SourceEstimate && r.Source != SourceActual {
		return ErrInvalidRecord
	}
	if r.Outcome != "" && (r.Source != SourceActual || (r.Outcome != OutcomeSuccess && r.Outcome != OutcomeFailure)) {
		return ErrInvalidRecord
	}
	if !nonNegativeFinite(r.LatencyMillis) {
		return ErrInvalidRecord
	}
	if r.Requests < 0 || r.InputTokens < 0 || r.OutputTokens < 0 || r.Images < 0 ||
		r.ComputeMillis < 0 || !nonNegativeFinite(r.AudioSeconds) ||
		!nonNegativeFinite(r.VideoSeconds) || !nonNegativeFinite(r.Credits) {
		return ErrInvalidRecord
	}
	if r.Credits > 0 && strings.TrimSpace(r.CreditUnit) == "" {
		return ErrInvalidRecord
	}
	if r.Cost != nil && (!nonNegativeFinite(r.Cost.Amount) || strings.TrimSpace(r.Cost.Unit) == "") {
		return ErrInvalidRecord
	}
	if r.Source == SourceEstimate && r.SupersedesID != "" {
		return ErrInvalidRecord
	}
	if r.SupersedesID == r.ID {
		return ErrInvalidRecord
	}
	return nil
}

type Totals struct {
	Requests int64 `json:"requests"`
	InputTokens int64 `json:"inputTokens"`
	OutputTokens int64 `json:"outputTokens"`
	Images int64 `json:"images"`
	AudioSeconds float64 `json:"audioSeconds"`
	VideoSeconds float64 `json:"videoSeconds"`
	ComputeMillis int64 `json:"computeMillis"`
	Credits map[string]float64 `json:"credits"`
	Costs map[string]float64 `json:"costs"`
}

type Ledger struct {
	mu sync.RWMutex
	records []Record
	ids map[string]struct{}
	file *os.File
	writeErr error
	closed bool
}

func New() *Ledger {
	return &Ledger{ids: make(map[string]struct{})}
}

// Open loads an append-only JSON Lines ledger and keeps the file open for
// durable appends. A malformed line fails closed instead of silently dropping
// historical usage.
func Open(path string) (*Ledger, error) {
	if strings.TrimSpace(path) == "" {
		return nil, fmt.Errorf("%w: file path is required", ErrInvalidRecord)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, fmt.Errorf("create usage ledger directory: %w", err)
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR|os.O_APPEND, 0o600)
	if err != nil {
		return nil, err
	}
	ledger := New()
	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 4096), 4*1024*1024)
	line := 0
	for scanner.Scan() {
		line++
		var record Record
		if err := json.Unmarshal(scanner.Bytes(), &record); err != nil {
			file.Close()
			return nil, fmt.Errorf("decode usage ledger line %d: %w", line, err)
		}
		if err := record.Validate(); err != nil {
			file.Close()
			return nil, fmt.Errorf("validate usage ledger line %d: %w", line, err)
		}
		if _, exists := ledger.ids[record.ID]; exists {
			file.Close()
			return nil, fmt.Errorf("duplicate usage ledger ID on line %d: %s", line, record.ID)
		}
		ledger.records = append(ledger.records, record)
		ledger.ids[record.ID] = struct{}{}
	}
	if err := scanner.Err(); err != nil {
		file.Close()
		return nil, err
	}
	if _, err := file.Seek(0, io.SeekEnd); err != nil {
		file.Close()
		return nil, err
	}
	ledger.file = file
	return ledger, nil
}

// Close flushes and closes the persistent ledger. In-memory ledgers may also
// be closed to prevent further writes.
func (l *Ledger) Close() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed {
		return nil
	}
	l.closed = true
	if l.file == nil {
		return nil
	}
	if err := l.file.Sync(); err != nil {
		l.file.Close()
		return err
	}
	return l.file.Close()
}

func (l *Ledger) Append(record Record) error {
	if err := record.Validate(); err != nil {
		return err
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed {
		return ErrClosed
	}
	if l.writeErr != nil {
		return l.writeErr
	}
	if l.ids == nil {
		l.ids = make(map[string]struct{})
	}
	if _, exists := l.ids[record.ID]; exists {
		return ErrDuplicateID
	}
	record.Cost = cloneCost(record.Cost)
	if l.file != nil {
		encoded, err := json.Marshal(record)
		if err != nil {
			return err
		}
		encoded = append(encoded, byte(10))
		written, err := l.file.Write(encoded)
		if err != nil {
			l.writeErr = err
			return err
		}
		if written != len(encoded) {
			l.writeErr = io.ErrShortWrite
			return l.writeErr
		}
		if err := l.file.Sync(); err != nil {
			l.writeErr = err
			return err
		}
	}
	l.records = append(l.records, record)
	l.ids[record.ID] = struct{}{}
	return nil
}

// Records returns a defensive copy of events in [start, end). A zero start or
// end means unbounded on that side.
func (l *Ledger) Records(start, end time.Time) ([]Record, error) {
	if !start.IsZero() && !end.IsZero() && !start.Before(end) {
		return nil, ErrInvalidWindow
	}
	l.mu.RLock()
	defer l.mu.RUnlock()
	out := make([]Record, 0, len(l.records))
	for _, record := range l.records {
		if !start.IsZero() && record.OccurredAt.Before(start) {
			continue
		}
		if !end.IsZero() && !record.OccurredAt.Before(end) {
			continue
		}
		copy := record
		copy.Cost = cloneCost(record.Cost)
		out = append(out, copy)
	}
	return out, nil
}

// ReserveEstimate evaluates and durably appends an estimate while holding the
// ledger lock. This prevents concurrent tool invocations from both passing the
// same request/token/cost ceiling before either reservation becomes visible.
func (l *Ledger) ReserveEstimate(policy executionpolicy.Policy, start, end time.Time, proposed Record, approvalGranted bool) (Decision, error) {
	if l == nil {
		return Decision{}, errors.New("usage ledger is unavailable")
	}
	if err := policy.Validate(); err != nil {
		return Decision{}, err
	}
	if err := proposed.Validate(); err != nil {
		return Decision{}, err
	}
	if proposed.Source != SourceEstimate {
		return Decision{}, ErrInvalidRecord
	}
	if !start.IsZero() && !end.IsZero() && !start.Before(end) {
		return Decision{}, ErrInvalidWindow
	}

	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed {
		return Decision{}, ErrClosed
	}
	if l.writeErr != nil {
		return Decision{}, l.writeErr
	}

	snapshot := &Ledger{records: append([]Record(nil), l.records...)}
	decision, err := snapshot.Evaluate(policy, start, end, proposed)
	if err != nil {
		return Decision{}, err
	}
	if decision.Blocked || (decision.ApprovalRequired && !approvalGranted) {
		decision.Allowed = false
		return decision, nil
	}
	if l.ids == nil {
		l.ids = make(map[string]struct{})
	}
	if _, exists := l.ids[proposed.ID]; exists {
		return Decision{}, ErrDuplicateID
	}
	proposed.Cost = cloneCost(proposed.Cost)
	if l.file != nil {
		encoded, err := json.Marshal(proposed)
		if err != nil {
			return Decision{}, err
		}
		encoded = append(encoded, byte(10))
		written, err := l.file.Write(encoded)
		if err != nil {
			l.writeErr = err
			return Decision{}, err
		}
		if written != len(encoded) {
			l.writeErr = io.ErrShortWrite
			return Decision{}, l.writeErr
		}
		if err := l.file.Sync(); err != nil {
			l.writeErr = err
			return Decision{}, err
		}
	}
	l.records = append(l.records, proposed)
	l.ids[proposed.ID] = struct{}{}
	decision.Allowed = true
	return decision, nil
}

// EffectiveRecords omits estimates that have been superseded by provider-reported
// actual usage, matching the records counted by Snapshot.
func (l *Ledger) EffectiveRecords(start, end time.Time) ([]Record, error) {
	records, err := l.Records(start, end)
	if err != nil {
		return nil, err
	}
	return effectiveRecords(records), nil
}

func (l *Ledger) Snapshot(start, end time.Time) (Totals, error) {
	records, err := l.Records(start, end)
	if err != nil {
		return Totals{}, err
	}
	return aggregate(records)
}

// ModelPerformance summarizes observed outcomes from completed, user-requested
// chat generations. It ignores estimates, model tests, and legacy records
// without an explicit outcome.
type ModelPerformance struct {
	ProviderID string `json:"providerId"`
	ModelID string `json:"modelId"`
	Requests int64 `json:"requests"`
	Successes int64 `json:"successes"`
	Failures int64 `json:"failures"`
	Reliability float64 `json:"reliability"`
	AverageLatencyMillis float64 `json:"averageLatencyMillis"`
}

func (l *Ledger) ModelPerformance(start, end time.Time) ([]ModelPerformance, error) {
	records, err := l.Records(start, end)
	if err != nil { return nil, err }
	type aggregate struct {
		performance ModelPerformance
		latencySamples int64
	}
	byModel := make(map[string]*aggregate)
	for _, record := range effectiveRecords(records) {
		if record.Source != SourceActual || record.Operation != "chat" ||
			(record.Outcome != OutcomeSuccess && record.Outcome != OutcomeFailure) {
			continue
		}
		key := record.ProviderID + "\x00" + record.ModelID
		item := byModel[key]
		if item == nil {
			item = &aggregate{performance: ModelPerformance{ProviderID: record.ProviderID, ModelID: record.ModelID}}
			byModel[key] = item
		}
		item.performance.Requests++
		if record.Outcome == OutcomeSuccess { item.performance.Successes++ } else { item.performance.Failures++ }
		if record.LatencyMillis > 0 {
			item.performance.AverageLatencyMillis += record.LatencyMillis
			item.latencySamples++
		}
	}
	out := make([]ModelPerformance, 0, len(byModel))
	for _, item := range byModel {
		if item.performance.Requests > 0 {
			item.performance.Reliability = float64(item.performance.Successes) / float64(item.performance.Requests)
		}
		if item.latencySamples > 0 {
			item.performance.AverageLatencyMillis /= float64(item.latencySamples)
		}
		out = append(out, item.performance)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].ProviderID == out[j].ProviderID { return out[i].ModelID < out[j].ModelID }
		return out[i].ProviderID < out[j].ProviderID
	})
	return out, nil
}

type Decision struct {
	Allowed bool `json:"allowed"`
	ApprovalRequired bool `json:"approvalRequired"`
	Blocked bool `json:"blocked"`
	Reasons []string `json:"reasons,omitempty"`
}

// Evaluate checks a proposed estimate against the resolved policy and usage
// already recorded in the selected time window. It never performs inference.
func (l *Ledger) Evaluate(policy executionpolicy.Policy, start, end time.Time, proposed Record) (Decision, error) {
	if err := policy.Validate(); err != nil {
		return Decision{}, err
	}
	if err := proposed.Validate(); err != nil {
		return Decision{}, err
	}
	if proposed.Source != SourceEstimate {
		return Decision{}, ErrInvalidRecord
	}
	if !start.IsZero() && !end.IsZero() && !start.Before(end) {
		return Decision{}, ErrInvalidWindow
	}
	decision := Decision{Allowed: true}
	requireApproval := func(reason string) {
		decision.ApprovalRequired = true
		decision.Reasons = append(decision.Reasons, reason)
	}
	block := func(reason string) {
		decision.Blocked = true
		decision.Reasons = append(decision.Reasons, reason)
	}

	if policy.Mode == executionpolicy.ModeManual {
		block("manual-selection-required")
		decision.Allowed = false
		return decision, nil
	}
	if policy.Mode == executionpolicy.ModeApproval {
		requireApproval("policy-requires-approval")
	}
	if proposed.ExternalProvider && !policy.AllowExternalProviders {
		block("external-providers-disabled")
	}
	if proposed.ExternalData && policy.RequireApprovalForExternalData {
		requireApproval("external-data-approval-required")
	}
	if proposed.Cost == nil {
		if policy.RequireApprovalForUnknownCost || policy.MaxEstimatedCost != nil {
			requireApproval("unknown-cost")
		}
	} else if policy.MaxEstimatedCost != nil && proposed.Cost.Unit != policy.MaxEstimatedCost.Unit {
		return Decision{}, ErrIncompatibleCostUnit
	}

	records, err := l.Records(start, end)
	if err != nil {
		return Decision{}, err
	}
	records = effectiveRecords(records)
	var totals Totals
	for _, record := range records {
		addRecord(&totals, record)
	}
	projected := totals
	addRecord(&projected, proposed)

	if policy.MaxRequests > 0 && projected.Requests > int64(policy.MaxRequests) {
		block("request-budget-exceeded")
	}
	totalTokens := projected.InputTokens + projected.OutputTokens
	if policy.MaxTokens > 0 && totalTokens > int64(policy.MaxTokens) {
		block("token-budget-exceeded")
	}
	if policy.MaxEstimatedCost != nil && proposed.Cost != nil {
		for unit := range projected.Costs {
			if unit != policy.MaxEstimatedCost.Unit {
				return Decision{}, ErrIncompatibleCostUnit
			}
		}
		current := projected.Costs[policy.MaxEstimatedCost.Unit]
		if current > policy.MaxEstimatedCost.Amount {
			block("cost-budget-exceeded")
		}
	}
	decision.Allowed = !decision.Blocked && !decision.ApprovalRequired
	return decision, nil
}

func aggregate(records []Record) (Totals, error) {
	var totals Totals
	for _, record := range effectiveRecords(records) {
		addRecord(&totals, record)
	}
	return totals, nil
}

func effectiveRecords(records []Record) []Record {
	superseded := make(map[string]struct{})
	for _, record := range records {
		if record.SupersedesID != "" {
			superseded[record.SupersedesID] = struct{}{}
		}
	}
	out := make([]Record, 0, len(records))
	for _, record := range records {
		if _, replaced := superseded[record.ID]; !replaced {
			out = append(out, record)
		}
	}
	return out
}

func addRecord(totals *Totals, record Record) {
	totals.Requests += record.Requests
	totals.InputTokens += record.InputTokens
	totals.OutputTokens += record.OutputTokens
	totals.Images += record.Images
	totals.AudioSeconds += record.AudioSeconds
	totals.VideoSeconds += record.VideoSeconds
	totals.ComputeMillis += record.ComputeMillis
	if record.Credits > 0 {
		if totals.Credits == nil {
			totals.Credits = make(map[string]float64)
		}
		totals.Credits[record.CreditUnit] += record.Credits
	}
	if record.Cost != nil {
		if totals.Costs == nil {
			totals.Costs = make(map[string]float64)
		}
		totals.Costs[record.Cost.Unit] += record.Cost.Amount
	}
}

func nonNegativeFinite(value float64) bool {
	return value >= 0 && !math.IsNaN(value) && !math.IsInf(value, 0)
}

func cloneCost(cost *Cost) *Cost {
	if cost == nil {
		return nil
	}
	copy := *cost
	return &copy
}
