# Ubi-Go

Welcome to Ubi-Go! This is a Go backend that talks to Ubisoft’s services so you don’t have to. It grabs player stats, profiles, and lets you report players (if you’re feeling spicy). It’s got a Python client, runs in Docker, and tries to make your life easier if you’re building tools around Ubisoft games. There are some unit tests (`go test ./...`), but nothing that talks to the real Ubisoft API.

---

## What’s Cool Here?

- **Get Ubisoft player stats and profiles** (for games like The Division 2)
- **Handles login/session stuff** so you don’t have to keep re-logging
- **Batch stats**: Ask for a bunch of players at once (it’ll split big requests for you)
- **API key auth**, managed from the command line
- **Caches stuff** with Redis (if you want)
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
	 Your `.env` is mounted into the container, not baked into the image. If you use plain `docker run`, mount it yourself: `-v "$(pwd)/.env:/app/ubi-go/.env:ro"`.
3. The API will be at [http://localhost:8080](http://localhost:8080) (unless you change the port in `.env`).
4. Create an API key and send it in the `X-Api-Key` header (see [API Keys](#api-keys)):
	 ```bash
	 make api-key add NAME=my-bot DOCKER=1
	 ```

---

## API Keys

Every endpoint except `/` and `/health` needs an API key in the `X-Api-Key` header. Without a valid one you get a `401`.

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

---

## Environment Variables (aka .env)

See `env_sample` for all the options. The important ones:

- `APP_NAME` — Name for your app (shows in logs)
- `IS_DEV_MODE` — `true` turns off API key authentication
- `API_PORT` — What port to run on
- `COMPOSE_PROFILES` — `redis` starts the bundled Redis container (see below)
- `REDIS_HOST`, `REDIS_PORT`, `REDIS_PASS` — Redis settings (if you want caching)
- `UBISOFT_ACCOUNTS` — Your Ubisoft login(s) as a JSON array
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
- **Python client**: See `python/UbiGo.py` for a ready-to-go API client. Pass your key with `UbiGoClient("http://localhost:8080", api_key="YOUR_KEY")`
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
