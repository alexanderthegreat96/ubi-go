package api

import (
	"fmt"
	"net/http"
)

func (h *Handlers) GetProfile(w http.ResponseWriter, r *http.Request) {
	uid := r.URL.Query().Get("uid")
	username := r.URL.Query().Get("username")
	platform := r.URL.Query().Get("platform")
	if uid != "" {
		profile, err := h.profileService.GetProfileByUid(uid)
		if err != nil {
			WriteError(w, http.StatusBadRequest, fmt.Sprintf("Failed to retrieve profile: %v", err))
			return
		}
		WriteSuccess(w, http.StatusOK, profile, "Profile retrieved successfully")
		return
	}

	if username != "" && platform != "" {
		profile, err := h.profileService.GetProfileByUsername(username, platform)
		if err != nil {
			WriteError(w, http.StatusNotFound, err.Error())
			return
		}
		WriteSuccess(w, http.StatusOK, profile, "Profile retrieved successfully")
		return
	}

	WriteError(w, http.StatusBadRequest, "Missing required parameters: uid or (username and platform)")
}

func profileDocs(baseURL string) []EndpointDoc {
	profileExample := map[string]string{
		"IdOnPlatform":   "a1b2c3d4-e5f6-7890-abcd-ef1234567890",
		"NameOnPlatform": "PlayerName",
		"PlatformType":   "uplay",
		"ProfileId":      "a1b2c3d4-e5f6-7890-abcd-ef1234567890",
		"UserId":         "a1b2c3d4-e5f6-7890-abcd-ef1234567890",
	}

	return []EndpointDoc{
		{
			Path:        "/profile",
			Method:      http.MethodGet,
			Status:      statusStable,
			Summary:     "Look up a Ubisoft profile",
			Description: "Resolves a profile either by Ubisoft UID, or by username + platform. If uid is given it takes precedence and username/platform are ignored.",
			QueryParams: []ParamDoc{
				{Name: "uid", Type: "string (UUID)", Required: "one of: uid OR username+platform", Description: "Ubisoft profile id", Example: "a1b2c3d4-e5f6-7890-abcd-ef1234567890"},
				{Name: "username", Type: "string", Required: "with platform, when uid is absent", Description: "Name on the platform (case-insensitive on Ubisoft's side)", Example: "PlayerName"},
				{Name: "platform", Type: "string", Required: "with username, when uid is absent", Description: "Platform the username belongs to", Allowed: platformSlugs, Example: "uplay"},
			},
			Caching: "Cached per uid, and per username+platform.",
			Notes:   []string{"Username search is global across Ubisoft, not scoped to a single game.", "When several profiles match a username, the first match is returned."},
			Example: &ExampleDoc{
				Request: "GET /profile?username=PlayerName&platform=uplay",
				Curl:    fmt.Sprintf("curl \"%s/profile?username=PlayerName&platform=uplay\"", baseURL),
			},
			Responses: []ResponseDoc{
				{Status: http.StatusOK, Description: "Profile found", Example: okExample(profileExample, "Profile retrieved successfully")},
				{Status: http.StatusBadRequest, Description: "Missing parameters, or lookup by uid failed", Example: errExample("Missing required parameters: uid or (username and platform)")},
				{Status: http.StatusNotFound, Description: "No profile matches username+platform", Example: errExample("no profile found, retry with a different name")},
			},
		},
	}
}
