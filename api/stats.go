package api

import (
	"fmt"
	"net/http"
	"strings"
)

func (h *Handlers) GetStats(w http.ResponseWriter, r *http.Request) {
	gameId := r.URL.Query().Get("gameId")
	platform := r.URL.Query().Get("platform")
	uidsParam := r.URL.Query().Get("uids")

	if gameId == "" || platform == "" || uidsParam == "" {
		WriteError(w, http.StatusBadRequest, "Missing required parameters: gameId, platform, uids")
		return
	}

	uids := strings.Split(uidsParam, ",")
	for i, uid := range uids {
		uids[i] = strings.TrimSpace(uid)
	}

	if len(uids) > 20 {
		h.handleStatsBatch(w, gameId, platform, uids)
		return
	}

	statsData, err := h.statsService.GetStats(gameId, uids)
	if err != nil {
		WriteError(w, http.StatusBadRequest, fmt.Sprintf("Failed to retrieve stats: %v", err))
		return
	}

	WriteSuccess(w, http.StatusOK, statsData, "Stats retrieved successfully")
}

func (h *Handlers) handleStatsBatch(w http.ResponseWriter, gameId string, platform string, uids []string) {
	const batchSize = 20
	var allStats []map[string]any

	for i := 0; i < len(uids); i += batchSize {
		end := min(i+batchSize, len(uids))

		batch := uids[i:end]
		statsData, err := h.statsService.GetStats(gameId, batch)
		if err != nil {
			WriteError(w, http.StatusBadRequest, fmt.Sprintf("Failed to retrieve batch stats: %v", err))
			return
		}

		allStats = append(allStats, statsData...)
	}

	WriteSuccess(w, http.StatusOK, allStats, fmt.Sprintf("Stats retrieved successfully for %d players", len(uids)))
}

func (h *Handlers) GetStatsCard(w http.ResponseWriter, r *http.Request) {
	uid := r.URL.Query().Get("uid")
	spaceId := r.URL.Query().Get("spaceId")
	if uid == "" || spaceId == "" {
		WriteError(w, http.StatusBadRequest, "Missing required parameters: uid, spaceId")
		return
	}

	stats, err := h.statsService.GetStatsCard(spaceId, uid)
	if err != nil {
		WriteError(w, http.StatusNotFound, err.Error())
		return
	}
	WriteSuccess(w, http.StatusOK, stats, "Statscard retrieved successfully")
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
			Caching: "Cached per profileId + spaceId. Each item carries \"cached\": true when served from cache.",
			Notes:   []string{"Profiles Ubisoft returns no stats for are omitted, so the result can be shorter than uids.", "If any batch fails, the whole request fails."},
			Example: &ExampleDoc{
				Request: "GET /stats?gameId=<spaceId>&platform=uplay&uids=<uid1>,<uid2>",
				Curl:    fmt.Sprintf("curl \"%s/stats?gameId=<spaceId>&platform=uplay&uids=<uid1>,<uid2>\"", baseURL),
			},
			Responses: []ResponseDoc{
				{Status: http.StatusOK, Description: "Stats per profile", Example: okExample([]map[string]any{
					{"profileId": "<uid1>", "cached": false, "stats": map[string]any{"<statName>": "<value>"}},
				}, "Stats retrieved successfully")},
				{Status: http.StatusBadRequest, Description: "Missing parameters or Ubisoft request failed", Example: errExample("Missing required parameters: gameId, platform, uids")},
			},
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
			Caching: "Cached per uid + spaceId.",
			Example: &ExampleDoc{
				Request: "GET /statscard?uid=<uid>&spaceId=<spaceId>",
				Curl:    fmt.Sprintf("curl \"%s/statscard?uid=<uid>&spaceId=<spaceId>\"", baseURL),
			},
			Responses: []ResponseDoc{
				{Status: http.StatusOK, Description: "Statscard found", Example: okExample(map[string]any{"<statName>": "<value>"}, "Statscard retrieved successfully")},
				{Status: http.StatusBadRequest, Description: "Missing parameters", Example: errExample("Missing required parameters: uid, spaceId")},
				{Status: http.StatusNotFound, Description: "No statscard for this profile/game, or Ubisoft request failed", Example: errExample("No statscard data found for this UID")},
			},
		},
	}
}
