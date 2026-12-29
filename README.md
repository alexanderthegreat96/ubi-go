# Ubi-Go

Welcome to Ubi-Go! This is a Go backend that talks to Ubisoft’s services so you don’t have to. It grabs player stats, profiles, and lets you report players (if you’re feeling spicy). It’s got a Python client, runs in Docker, and tries to make your life easier if you’re building tools around Ubisoft games. There are some unit tests (`go test ./...`), but nothing that talks to the real Ubisoft API.

---

## What’s Cool Here?

- **Get Ubisoft player stats and profiles** (for games like The Division 2)
- **Handles login/session stuff** so you don’t have to keep re-logging
- **Batch stats**: Ask for a bunch of players at once (it’ll split big requests for you)
- **API key auth**, managed from the command line
- **Caches stuff**, and keeps serving it when Ubisoft is down or blocks logins
- **Logs requests** and gives you clear error messages
- **Works with Docker** (just run it, no Go knowledge needed)
- **Python client** included for easy scripting

---

## Quick Start (for Lazy People)

1. Clone this repo and copy the sample env:
	 ```bash
	 git clone <repo-url>
	 cd ubi-go
	 cp env_sample .env  # Edit .env with your Ubisoft login info
	 ```
2. Build and run with Docker Compose:
	 ```bash
	 docker-compose up --build
	 ```
	 Your `.env` is mounted into the container, not baked into the image. If you use plain `docker run`, mount it yourself: `-v "$(pwd)/.env:/app/ubi-go/.env:ro"`. Mount `caching/` too (`-v "$(pwd)/caching:/app/ubi-go/caching"`), so the saved Ubisoft session survives a new container.
3. The API will be at [http://localhost:8080](http://localhost:8080) (unless you change the port in `.env`).
4. Create an API key and send it in the `X-Api-Key` header (see [API Keys](#api-keys)):
	 ```bash
	 make api-key add NAME=my-bot DOCKER=1
	 ```

---

## API Keys

Every endpoint except `/`, `/health` and `/ready` needs an API key in the `X-Api-Key` header. Without a valid one you get a `401`.

```bash
make api-key add NAME=my-bot     # Create a key and print it
make api-key remove NAME=my-bot  # Delete a key
make api-key list                # Show every key
```

Running in Docker? Add `DOCKER=1`, e.g. `make api-key add NAME=my-bot DOCKER=1`. No `make`? Use `go run . api-key add my-bot`.

```bash
curl -H "X-Api-Key: YOUR_KEY" "http://localhost:8080/profile?uid=USER_ID"
```

Keys are stored in plain text in `data/api-keys.json` (gitignored), so keep that file private. Changes apply right away, no restart needed. With plain `docker run`, mount the folder too: `-v "$(pwd)/data:/app/ubi-go/data"`.

**Dev mode:** `IS_DEV_MODE=true` in `.env` turns the key check off. `env_sample` ships with it on, so set it to `false` before exposing the server. Restart the server after changing it.

---

## All the API Endpoints (with Examples)

### 1. Health Check
**GET** `/health`

Just checks if the server is alive. Good for monitoring or if you’re paranoid.

**Example:**
```bash
curl http://localhost:8080/health
```
**Response:**
```json
{
	"success": true,
	"message": "Server is running",
	"data": { "status": "healthy" }
}
```

---

**GET** `/ready`

Tells you whether the server has a valid Ubisoft session: `200` if it does, `503` if not. Good for alerts.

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

A server that isn’t ready still serves cached data. So don’t use `/ready` to restart the container or to stop sending it traffic; use `/health` for that.

---

### 2. Get User Profile
**GET** `/profile?uid=USER_ID` or `/profile?username=NAME&platform=PLATFORM`

Get a player’s Ubisoft profile by their UID, or by username+platform.

**Example:**
```bash
curl -H "X-Api-Key: YOUR_KEY" "http://localhost:8080/profile?uid=97d52709-b1ce-446d-bd66-c0312b99f0b4"
```
or
```bash
curl -H "X-Api-Key: YOUR_KEY" "http://localhost:8080/profile?username=CoolPlayer&platform=uplay"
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

### 3. Get Game Stats
**GET** `/stats?gameId=GAME_ID&platform=PLATFORM&uids=UID1,UID2,...`

Get stats for one or more players. You can ask for up to 20 at once; if you send more, it’ll batch them for you.

**Example:**
```bash
curl -H "X-Api-Key: YOUR_KEY" "http://localhost:8080/stats?gameId=60859c37-949d-49e2-8fc8-6d8dc40f1a9e&platform=uplay&uids=uid1,uid2"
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
			"stats": { "pvp_kills": 150, "pvp_deaths": 45 }
		}
	]
}
```

---

If Ubisoft is unavailable, you get what the cache has. Outdated items carry `"stale": true` and `"cachedAt"`, and players without any cached stats are listed in a top-level `missing`:
```json
{
	"success": true,
	"message": "Stats could not be retrieved for 1 of 2 players; see missing",
	"data": [
		{
			"profileId": "uid1",
			"cached": true,
			"stale": true,
			"cachedAt": "2026-01-02T15:04:05Z",
			"stats": { "pvp_kills": 150, "pvp_deaths": 45 }
		}
	],
	"missing": ["uid2"]
}
```

---

### 4. Report a Player
**POST** `/report`

Send a report about a player (cheating, toxicity, etc). You’ll need to send a JSON body with the details. (Check the API for the exact payload.)

**Example:**
```bash
curl -X POST http://localhost:8080/report -H "X-Api-Key: YOUR_KEY" -H "Content-Type: application/json" -d '{ "platform": "uplay", "productInstallmentId": "4969", "reportedUsername": "PlayerName", "description": "Cheating: aimbot in ranked match" }'
```

Heads up: this one is only partly working. The captcha `token` is sent empty, so Ubisoft may reject the report.

---

### 5. Get Games List
**GET** `/games?platform=PLATFORM`

Supposed to list available games for a platform. (Not implemented yet, so don’t expect much!)

---


### 6. Get Stat Card
**GET** `/statscard?uid=UID&spaceId=GAME_ID`

Get a stat card for a player in a specific game. This gives you a summary of their stats in a nice, compact format.

**Example:**
```bash
curl -H "X-Api-Key: YOUR_KEY" "http://localhost:8080/statscard?uid=some-uid&spaceId=some-game-id"
```

**Response:**
```json
{
	"success": true,
	"message": "Statscard retrieved successfully",
	"data": {
		"statName": "value",
		"statName2": "value2"
	}
}
```

---

### 7. Check Username Availability
**GET** `/username/check?username=NAME&platform=PLATFORM`

Supposed to check if a username is available. (Not implemented yet either.)

---

## Error Responses

If something goes wrong, you’ll get:
```json
{
	"success": false,
	"error": "What went wrong"
}
```

| Status | Meaning |
|---|---|
| `400` | Your request is missing something or is invalid |
| `401` | API key missing or wrong |
| `404` | Ubisoft has no such profile or statscard |
| `502` | Ubisoft answered with an error, e.g. because an id is malformed |
| `503` | Ubisoft can’t be reached or blocks the server, and nothing is cached. Wait for the seconds in the `Retry-After` header |

`/profile` and `/statscard` add `"cachedAt"` to a cached response, and `"stale": true` if it is outdated and only served because Ubisoft is unavailable.

---

## When Ubisoft Blocks Logins

Ubisoft’s bot protection sometimes refuses the server’s login. When that happens:

- **Cached data is still served**, marked as `stale` once it is past its normal lifetime, for up to `CACHE_STALE_DURATION` after that.
- **Login attempts back off** instead of hammering Ubisoft. `/ready` shows the reason and the time of the next attempt.
- **Anything that was never fetched before can’t be served.** Those requests get a `503` until there is a session again. The same goes for data lost in a restart: without Redis the cache lives in memory only.

If it doesn’t recover by itself, you can sign in to your own account and give the server that session:

1. Open the network tab of your normal browser’s developer tools and sign in at <https://connect.ubisoft.com> with "Remember me" ticked.
2. Save the JSON response of the `POST /v3/profiles/sessions` request to a file, e.g. `session.json`.
3. Import it. A running server picks it up within a minute, no restart needed:
	 ```bash
	 ubi-go session import session.json
	 ubi-go session status   # Shows whether the saved session is valid
	 ```
	 With Docker, pipe it in:
	 ```bash
	 docker compose exec -T ubi-go ./ubi-go session import < session.json
	 docker compose exec ubi-go ./ubi-go session status
	 ```
	 From source, use `go run . session import session.json` in the project folder.
4. **Delete the file.** It is a credential: whoever has it can use your account.

---

## Environment Variables (aka .env)

See `env_sample` for all the options. The important ones:

- `APP_NAME` — Name for your app (shows in logs)
- `IS_DEV_MODE` — `true` turns off API key authentication
- `API_PORT` — What port to run on
- `COMPOSE_PROFILES` — `redis` starts the bundled Redis container (see below)
- `REDIS_HOST`, `REDIS_PORT`, `REDIS_PASS` — Redis settings (if you want caching)
- `UBISOFT_ACCOUNTS` — Your Ubisoft login(s) as a JSON array
- `CACHE_STALE_DURATION` — How many seconds outdated data is kept for when Ubisoft is unavailable (default 7 days, `0` turns it off)
- `CHROMIUM_CMD` — Path to Chromium (for headless login, if needed)

### Redis (optional)

`env_sample` uses the Redis container from `docker-compose.yml`. It keeps cached stats and your Ubisoft session in a Docker volume, so rebuilding the API does not force a new login.

| You want | `COMPOSE_PROFILES` | `REDIS_HOST` |
|---|---|---|
| The bundled container | `redis` | `redis` |
| Your own Redis server | remove it | its address |
| No Redis | remove it | leave empty |

The container is only reachable from inside Docker, so `make run` cannot use it. If you set `REDIS_PASS`, the container uses that password. Run `make down` before turning the container off, and `make docker-purge` to delete its data.

---

## Dev Stuff

- **Go backend**: Main code is in `main.go`, with logic in `api/` and `internal/`
- **Python client**: See `python/UbiGo.py` for a ready-to-go API client. Pass your key with `UbiGoClient("http://localhost:8080", api_key="YOUR_KEY")`. Results are normal dicts and lists that also have `.stale`, `.cached_at` and `.missing`. GETs are retried after a short `503`; `max_retries=0` turns that off
- **Docker**: See `Dockerfile` and `docker-compose.yml`
- **Make**: run `make` to list every command (`make run`, `make check`, `make up`, `make logs`, ...)

---

## License

MIT License. Use it, break it, fix it, just don’t blame me if Ubisoft changes their API!

---

## Development

- **Go Backend**: Main entrypoint is [`main.go`](main.go). Core logic in [`api/`](api/) and [`internal/`](internal/).
- **Python Client**: See [`python/UbiGo.py`](python/UbiGo.py) for a ready-to-use API client.
- **Docker**: See [`Dockerfile`](Dockerfile) and [`docker-compose.yml`](docker-compose.yml).

---

## License

MIT License. See [LICENSE](LICENSE) if present.
