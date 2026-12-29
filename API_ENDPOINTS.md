# API Endpoints Documentation

## Base URL
`http://localhost:8080`

## Authentication
Send an API key in the `X-Api-Key` header. Every endpoint except `/`, `/health` and `/ready` requires one and returns `401` without it. Setting `IS_DEV_MODE=true` in `.env` turns the check off. See the README for how to manage keys.

```bash
curl -H "X-Api-Key: YOUR_KEY" "http://localhost:8080/profile?uid={uid}"
```

## Endpoints

### Health Check
**GET** `/health`

Check if the server is running.

**Response:**
```json
{
  "success": true,
  "message": "Server is running",
  "data": {
    "status": "healthy"
  }
}
```

---

### Readiness Check
**GET** `/ready`

Check if the server has a valid Ubisoft session. Returns `200` if it does and `503` if not.

**A server that is not ready still serves cached data.** Do not use this endpoint to restart the container or to stop all traffic to it; use `/health` for that.

**Response (`503`):**
```json
{
  "success": false,
  "data": {
    "sessionValid": false,
    "expiresAt": null,
    "lastError": "challenged",
    "nextAttempt": "2026-01-02T15:04:05Z"
  },
  "error": "No valid Ubisoft session; only cached data can be served"
}
```

- `expiresAt`: when the session expires, `null` without one
- `lastError`: why the last login failed (see [Ubisoft Outages](#ubisoft-outages)); left out when there is nothing to report
- `nextAttempt`: when the server may try to log in again; left out when it is not waiting

---

### Get User Profile
**GET** `/profile?uid={uid}`

Retrieve a user profile by UID.

**Parameters:**
- `uid` (required): User ID

**Example:**
```bash
curl -H "X-Api-Key: YOUR_KEY" "http://localhost:8080/profile?uid=97d52709-b1ce-446d-bd66-c0312b99f0b4"
```

**Response:**
```json
{
  "success": true,
  "message": "Profile retrieved successfully",
  "data": {
    "IdOnPlatform": "...",
    "NameOnPlatform": "...",
    "PlatformType": "pc",
    "ProfileId": "...",
    "UserId": "..."
  }
}
```

---

### Get Game Stats
**GET** `/stats?gameId={gameId}&platform={platform}&uids={uid1,uid2,...}`

Retrieve game statistics for one or more player IDs. Supports up to 20 UIDs per request; batches larger requests automatically.

**Parameters:**
- `gameId` (required): Game space ID (e.g., `60859c37-949d-49e2-8fc8-6d8dc40f1a9e` for Division 2)
- `platform` (required): Platform type (e.g., `uplay`)
- `uids` (required): Comma-separated list of player IDs

**Example:**
```bash
curl -H "X-Api-Key: YOUR_KEY" "http://localhost:8080/stats?gameId=60859c37-949d-49e2-8fc8-6d8dc40f1a9e&platform=uplay&uids=168b587a-4518-4d6a-b29f-7c8dde3e8862,e3c24627-230b-4e74-96bd-20f6106ede9b"
```

**Response:**
```json
{
  "success": true,
  "message": "Stats retrieved successfully",
  "data": [
    {
      "profileId": "...",
      "cached": false,
      "stats": {
        "pvp_kills": 150,
        "pvp_deaths": 45,
        ...
      }
    },
    ...
  ]
}
```

---

### Get Statscard
**GET** `/statscard?uid={uid}&spaceId={spaceId}`

Retrieve the statscard of one player as a `statName: value` map.

**Parameters:**
- `uid` (required): User ID
- `spaceId` (required): Game space ID

---

### Get Games List
**GET** `/games?platform={platform}`

Retrieve available games for a platform.

**Parameters:**
- `platform` (required): Platform type (e.g., `uplay`)

**Status:** ⚠️ Not yet implemented

---

### Check Username Availability
**GET** `/username/check?username={username}&platform={platform}`

Check if a username is available on a specified platform.

**Status:** ⚠️ Not yet implemented

---

## Error Responses

All error responses follow this format:

```json
{
  "success": false,
  "error": "Error message describing what went wrong"
}
```

**Common HTTP Status Codes:**
- `200 OK` - Successful request
- `400 Bad Request` - Missing or invalid parameters
- `401 Unauthorized` - API key missing or unknown
- `404 Not Found` - Unknown path, or Ubisoft has no such profile or statscard
- `501 Not Implemented` - Endpoint not yet implemented
- `500 Internal Server Error` - Server error
- `502 Bad Gateway` - Ubisoft answered with an error, for example because an id is malformed
- `503 Service Unavailable` - Ubisoft is unavailable and no cached data exists; the `Retry-After` header gives the seconds to wait

---

## Ubisoft Outages

While Ubisoft can't be reached or blocks the server's logins, cached data is served past its normal lifetime, for up to `CACHE_STALE_DURATION` seconds more (default 7 days, `0` turns this off). Data that was never fetched before can't be served and results in a `503`.

These optional fields appear next to `data`:

| Field | Endpoints | Meaning |
|---|---|---|
| `cachedAt` | `/profile`, `/statscard` | When the cached data was fetched from Ubisoft (RFC 3339) |
| `stale` | `/profile`, `/statscard` | `true` if the data is outdated and served because of an outage |
| `missing` | `/stats` | UIDs that could not be fetched. The status is still `200` as long as there is something to return |

In `/stats`, each outdated item has its own `"stale": true` and `"cachedAt"`. UIDs Ubisoft has no stats for are left out of `data` and are not listed in `missing`. A very long list of UIDs can also end up partly in `missing` if it takes over two minutes; request those again.

The error message of a `503` names one of these reasons:

| Reason | Meaning |
|---|---|
| `no_session` | The server is not logged in to Ubisoft |
| `challenged` | Blocked by bot protection |
| `rate_limited` | Too many requests |
| `server_error` | Ubisoft has an internal problem |
| `network` | Timeout or connection failure |

`/report` is never cached, queued or retried. After a `503` it may or may not have reached Ubisoft.

The README explains how to import a session from your own browser when logins stay blocked.

---

## Features

✅ **Automatic Batching**: Stats requests with >20 UIDs are automatically split into batches  
✅ **Response Caching**: Responses are cached, and served past their lifetime while Ubisoft is unavailable  
✅ **CORS Support**: Cross-origin requests are enabled  
✅ **Request Logging**: All requests are logged with timing information  
✅ **Error Handling**: Consistent error responses with helpful messages
