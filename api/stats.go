package api

import (
	"alexanderthegreat96/ubi-go/internal/stats"
	"alexanderthegreat96/ubi-go/internal/upstream"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"
)

func (h *Handlers) GetStats(w http.ResponseWriter, r *http.Request) {
	gameId := r.URL.Query().Get("gameId")
	platform := r.URL.Query().Get("platform")
	uidsParam := r.URL.Query().Get("uids")

	if gameId == "" || platform == "" || uidsParam == "" {
		WriteError(w, http.StatusBadRequest, "Missing required parameters: gameId, platform, uids")
		return
	}

	var uids []string
	for uid := range strings.SplitSeq(uidsParam, ",") {
		if uid = strings.TrimSpace(uid); uid != "" {
			uids = append(uids, uid)
		}
	}
	if len(uids) == 0 {
		WriteError(w, http.StatusBadRequest, "Missing required parameters: gameId, platform, uids")
		return
	}

	h.handleStatsBatch(w, r, gameId, uids)
}

const (
	statsBatchSize = 20

	// statsBatchBudget is how long /stats keeps starting batches. A request can
	// hold thousands of uids; the rest is reported as missing.
	statsBatchBudget = 2 * time.Minute
)

// handleStatsBatch returns whatever could be fetched. The request fails only if
// no batch brought a result.
func (h *Handlers) handleStatsBatch(w http.ResponseWriter, r *http.Request, gameId string, uids []string) {
	start := time.Now()
	allStats := []map[string]any{}
	var missing []string
	var failure error
	answered := false

	for batch := range slices.Chunk(uids, statsBatchSize) {
		if time.Since(start) > statsBatchBudget {
			h.logger.Printf("/stats: out of time, skipping %d uids", len(batch))
			missing = append(missing, batch...)
			continue
		}

		statsData, err := h.statsService.GetStats(gameId, batch)
		allStats = append(allStats, statsData...)
		if err == nil {
			answered = true
			continue
		}

		var partial *stats.PartialError
		if errors.As(err, &partial) {
			missing = append(missing, partial.Missing...)
		} else {
			missing = append(missing, batch...)
		}
		h.logger.Printf("/stats: batch failed: %v", err)
		// An outage tells the client to retry, so it wins over other errors.
		if _, unavailable := upstream.AsUnavailable(err); unavailable || failure == nil {
			failure = err
		}
	}

	if failure != nil && !answered && len(allStats) == 0 {
		h.writeServiceError(w, r, failure)
		return
	}

	message := "Stats retrieved successfully"
	if len(missing) > 0 {
		message = fmt.Sprintf("Stats could not be retrieved for %d of %d players; see missing", len(missing), len(uids))
	} else if len(uids) > statsBatchSize {
		message = fmt.Sprintf("Stats retrieved successfully for %d players", len(uids))
	}
	WriteJSON(w, http.StatusOK, Response{Success: true, Message: message, Data: allStats, Missing: missing})
}

func (h *Handlers) GetStatsCard(w http.ResponseWriter, r *http.Request) {
	uid := r.URL.Query().Get("uid")
	spaceId := r.URL.Query().Get("spaceId")
	if uid == "" || spaceId == "" {
		WriteError(w, http.StatusBadRequest, "Missing required parameters: uid, spaceId")
		return
	}

	card, freshness, err := h.statsService.GetStatsCardWithMeta(spaceId, uid)
	if err != nil {
		h.writeServiceError(w, r, err)
		return
	}
	writeCacheable(w, card, freshness, "Statscard retrieved successfully")
}

func statsDocs(baseURL string) []EndpointDoc {
	return []EndpointDoc{
		{
			Path:        "/stats",
			Method:      http.MethodGet,
			Status:      statusStable,
			Summary:     "Get game stats for one or more profiles",
			Description: "Fetches raw Ubisoft stats for each profile in the given game space. Requests with more than 20 uids are split into batches of 20 automatically and the results concatenated.",
			QueryParams: []ParamDoc{
				{Name: "gameId", Type: "string (UUID)", Required: "yes", Description: "Ubisoft spaceId of the game", Example: "6edd234a-abff-4e90-9aab-b9b9c6e49ff7"},
				{Name: "platform", Type: "string", Required: "yes", Description: "Platform of the profiles. Currently validated for presence only; the spaceId determines the platform.", Allowed: platformSlugs, Example: "uplay"},
				{Name: "uids", Type: "string (comma-separated UUIDs)", Required: "yes", Description: "Profile ids to fetch stats for; whitespace around commas is trimmed", Example: "uid1,uid2,uid3"},
			},
			Caching: "Cached per profileId + spaceId. Each item carries \"cached\": true when served from cache. While Ubisoft is unavailable outdated items are returned with \"stale\": true and \"cachedAt\".",
			Notes:   []string{"Profiles Ubisoft returns no stats for are omitted, so the result can be shorter than uids.", "When some profiles can't be fetched, the others are returned with status 200 and the rest is listed in \"missing\". The request fails only if there is nothing to return."},
			Example: &ExampleDoc{
				Request: "GET /stats?gameId=<spaceId>&platform=uplay&uids=<uid1>,<uid2>",
				Curl:    fmt.Sprintf("curl \"%s/stats?gameId=<spaceId>&platform=uplay&uids=<uid1>,<uid2>\"", baseURL),
			},
			Responses: slices.Concat([]ResponseDoc{
				{Status: http.StatusOK, Description: "Stats per profile", Example: okExample([]map[string]any{
					{"profileId": "<uid1>", "cached": false, "stats": map[string]any{"<statName>": "<value>"}},
				}, "Stats retrieved successfully")},
				{Status: http.StatusOK, Description: "Partial result during an outage", Example: Response{Success: true, Message: "Stats could not be retrieved for 1 of 2 players; see missing", Data: []map[string]any{
					{"profileId": "<uid1>", "cached": true, "stale": true, "cachedAt": "2026-01-02T15:04:05Z", "stats": map[string]any{"<statName>": "<value>"}},
				}, Missing: []string{"<uid2>"}}},
				{Status: http.StatusBadRequest, Description: "Missing parameters", Example: errExample("Missing required parameters: gameId, platform, uids")},
			}, upstreamResponses()),
		},
		{
			Path:        "/statscard",
			Method:      http.MethodGet,
			Status:      statusStable,
			Summary:     "Get the statscard for a single profile",
			Description: "Returns the profile's statscard flattened into a statName -> value map.",
			QueryParams: []ParamDoc{
				{Name: "uid", Type: "string (UUID)", Required: "yes", Description: "Ubisoft profile id", Example: "a1b2c3d4-e5f6-7890-abcd-ef1234567890"},
				{Name: "spaceId", Type: "string (UUID)", Required: "yes", Description: "Ubisoft spaceId of the game", Example: "6edd234a-abff-4e90-9aab-b9b9c6e49ff7"},
			},
			Caching: "Cached per uid + spaceId. A cached result has cachedAt. While Ubisoft is unavailable an outdated one is returned with stale: true.",
			Example: &ExampleDoc{
				Request: "GET /statscard?uid=<uid>&spaceId=<spaceId>",
				Curl:    fmt.Sprintf("curl \"%s/statscard?uid=<uid>&spaceId=<spaceId>\"", baseURL),
			},
			Responses: slices.Concat([]ResponseDoc{
				{Status: http.StatusOK, Description: "Statscard found", Example: okExample(map[string]any{"<statName>": "<value>"}, "Statscard retrieved successfully")},
				{Status: http.StatusBadRequest, Description: "Missing parameters", Example: errExample("Missing required parameters: uid, spaceId")},
				{Status: http.StatusNotFound, Description: "No statscard for this profile/game", Example: errExample(noCardMessage)},
			}, upstreamResponses()),
		},
	}
}
