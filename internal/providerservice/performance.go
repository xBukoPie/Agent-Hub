package providerservice

import (
	"log/slog"
	"time"

	"github.com/xBukoPie/Agent-Hub/internal/modelgateway"
	"github.com/xBukoPie/Agent-Hub/internal/usageledger"
)

// recordChatOutcome replaces the conservative reservation with an actual
// request record and stores observed reliability/latency for routing.
func recordChatOutcome(
	ledger *usageledger.Ledger,
	logger *slog.Logger,
	estimateID, providerID, modelID string,
	external bool,
	outcome string,
	duration time.Duration,
	usage modelgateway.TokenUsage,
	estimatedCost *usageledger.Cost,
) {
	if ledger == nil { return }
	id, err := usageRecordID()
	if err != nil {
		if logger != nil { logger.Error("failed to create chat outcome record ID", "provider_id", providerID, "error", err) }
		return
	}
	record := usageledger.Record{
		ID: id,
		SupersedesID: estimateID,
		OccurredAt: time.Now().UTC(),
		ProviderID: providerID,
		ModelID: modelID,
		Operation: "chat",
		Source: usageledger.SourceActual,
		Requests: 1,
		InputTokens: int64(usage.InputTokens),
		OutputTokens: int64(usage.OutputTokens),
		ExternalProvider: external,
		ExternalData: external,
		Cost: estimatedCost,
		Outcome: outcome,
		LatencyMillis: float64(duration) / float64(time.Millisecond),
	}
	if err := ledger.Append(record); err != nil && logger != nil {
		logger.Error("failed to record chat outcome", "provider_id", providerID, "model_id", modelID, "error", err)
	}
}
