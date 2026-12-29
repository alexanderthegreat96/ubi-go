package api

import (
	"alexanderthegreat96/ubi-go/internal/report"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
)

func (h *Handlers) ReportHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		WriteError(w, http.StatusMethodNotAllowed, "Method not allowed; use POST")
		return
	}
	var payload report.ReportPayload
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		h.logger.Printf("/report: invalid JSON: %v", err)
		WriteError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}
	// A client that disconnects must not leave it unclear whether the report was sent.
	result, err := h.reportService.HandleReport(context.Background(), payload)
	if err != nil {
		h.writeServiceError(w, r, err)
		return
	}
	WriteSuccess(w, http.StatusOK, result, "Report sent successfully")
}

func reportDocs(baseURL string) []EndpointDoc {
	return []EndpointDoc{
		{
			Path:        "/report",
			Method:      http.MethodPost,
			Status:      statusPartial,
			Summary:     "Submit a player report to Ubisoft",
			Description: "Builds a Ubisoft CSHelp player-report case from the payload and submits it. The Ubisoft-specific case structure is assembled server-side.",
			Body: &BodyDoc{
				ContentType: "application/json",
				Fields: []ParamDoc{
					{Name: "platform", Type: "string", Required: "yes", Description: "Platform of the reported player", Allowed: platformSlugs},
					{Name: "productInstallmentId", Type: "string", Required: "yes", Description: "Ubisoft product installment id of the game (game-specific)", Example: "4969"},
					{Name: "reportedUsername", Type: "string", Required: "yes", Description: "Name of the reported player"},
					{Name: "description", Type: "string", Required: "yes", Description: "Free-text reason for the report"},
					{Name: "reportedVideoLink", Type: "string (URL)", Required: "no", Description: "Link to video evidence"},
					{Name: "reportedId", Type: "string (UUID)", Required: "no", Description: "Profile id of the reported player. Accepted but currently not forwarded to Ubisoft."},
				},
				Example: map[string]string{
					"platform":             "uplay",
					"productInstallmentId": "4969",
					"reportedUsername":     "PlayerName",
					"description":          "Cheating: aimbot in ranked match",
					"reportedVideoLink":    "https://example.com/clip",
				},
			},
			Notes: []string{"Partial: the request body's \"token\" field (captcha) is sent empty, so Ubisoft may reject submissions.", "Reports are never cached, queued or retried by the server. After a 503 the client decides whether to send the report again."},
			Example: &ExampleDoc{
				Request: "POST /report",
				Curl:    fmt.Sprintf("curl -X POST %s/report -H \"Content-Type: application/json\" -d '{\"platform\":\"uplay\",\"productInstallmentId\":\"4969\",\"reportedUsername\":\"PlayerName\",\"description\":\"Cheating\"}'", baseURL),
			},
			Responses: slices.Concat([]ResponseDoc{
				{Status: http.StatusOK, Description: "Report accepted; data is Ubisoft's raw response", Example: okExample(map[string]any{"<ubisoftField>": "<value>"}, "Report sent successfully")},
				{Status: http.StatusBadRequest, Description: "Invalid JSON, or missing/invalid fields", Example: errExample("missing required fields: platform, productInstallmentId, reportedUsername, description")},
				{Status: http.StatusMethodNotAllowed, Description: "Method other than POST", Example: errExample("Method not allowed; use POST")},
			}, upstreamResponses()),
		},
	}
}
