# Graph Report - ubi-go  (2026-12-07)

## Corpus Check
- 49 files · ~73,067 words
- Verdict: corpus is large enough that graph structure adds value.

## Summary
- 422 nodes · 687 edges · 39 communities (37 shown, 2 thin omitted)
- Extraction: 93% EXTRACTED · 7% INFERRED · 0% AMBIGUOUS · INFERRED: 47 edges (avg confidence: 0.8)
- Token cost: 0 input · 0 output

## Graph Freshness
- Built from commit: `4629faaa`
- Run `git rev-parse HEAD` and compare to check if the graph is stale.
- Run `graphify update .` after code changes (no API cost).

## Community Hubs (Navigation)
- Config
- Auth
- UbiGoClient
- auth_test.go
- Handlers
- common_test.go
- Cache
- Ubi-Go
- NewServer
- newTestHandlers
- Auth
- docs.go
- NewService
- Endpoints
- NewService
- ProfileService
- stats/types.go
- ReportService
- report/service_test.go
- stats/service_test.go
- GlobalService
- NewService
- Cache
- cache_test.go
- NewService
- global/service_test.go
- logger.go
- Config
- alexanderthegreat96/ubi-go

## God Nodes (most connected - your core abstractions)
1. `newTestAuth()` - 26 edges
2. `Handlers` - 19 edges
3. `Config` - 18 edges
4. `Auth` - 17 edges
5. `Cache` - 16 edges
6. `newTestHandlers()` - 15 edges
7. `UbiGoClient` - 13 edges
8. `WriteError()` - 12 edges
9. `CacheResult` - 11 edges
10. `WriteSuccess()` - 10 edges

## Surprising Connections (you probably didn't know these)
- `main()` --calls--> `NewServer()`  [INFERRED]
  main.go → api/server.go
- `init()` --calls--> `AppConfig()`  [INFERRED]
  main.go → internal/config/config.go
- `main()` --calls--> `NewAuth()`  [INFERRED]
  main.go → internal/auth/auth.go
- `main()` --calls--> `NewCache()`  [INFERRED]
  main.go → internal/cache/cache.go
- `NewServer()` --calls--> `NewHandlers()`  [INFERRED]
  api/server.go → api/handlers.go

## Import Cycles
- None detected.

## Communities (39 total, 2 thin omitted)

### Community 0 - "Config"
Cohesion: 0.06
Nodes (17): Account, Auth, Cache, Config, Logger, NewAuth(), Cache, EnvData (+9 more)

### Community 1 - "Auth"
Cohesion: 0.12
Nodes (15): dataDomeCookieFile, FailedLoginResponse, SuccesfulLoginResponse, UserData, encodeCredentials(), Auth, Client, Context (+7 more)

### Community 2 - "UbiGoClient"
Cohesion: 0.09
Nodes (19): Any, Exception, UbiGo Python Client ------------------- A comprehensive, type-annotated, and…, Retrieve the list of supported games. Raises UbiGoAPIError on error., Base exception for UbiGoClient errors., Get the root API index (endpoints and docs)., Submit a Ubisoft player report through the /report endpoint. The payload…, Raised when the API returns an error response. (+11 more)

### Community 3 - "auth_test.go"
Cohesion: 0.18
Nodes (29): Auth, T, newTestAuth(), TestEncodeCredentials(), TestForceExpire(), TestGetSessionId_NoSession(), TestGetSessionId_WithSession(), TestGetTicket_NoSession() (+21 more)

### Community 4 - "Handlers"
Cohesion: 0.18
Nodes (19): Handlers, Auth, Logger, ProfileService, ReportService, Request, ResponseWriter, StatsService (+11 more)

### Community 5 - "common_test.go"
Cohesion: 0.17
Nodes (15): Context, GlobalService, StatsService, FromJson(), GetRandomUserAgent(), T, TestFromJson(), TestFromJson_EmptyObject() (+7 more)

### Community 6 - "Cache"
Cohesion: 0.33
Nodes (5): CacheResult, Duration, Cache, Client, Context

### Community 7 - "Ubi-Go"
Cohesion: 0.11
Nodes (17): 1. Health Check, 2. Get User Profile, 3. Get Game Stats, 4. Report a Player, 5. Get Games List, 6. Get Stat Card, 7. Check Username Availability, All the API Endpoints (with Examples) (+9 more)

### Community 8 - "NewServer"
Cohesion: 0.16
Nodes (13): CORSMiddleware(), Logger, LoggingMiddleware(), responseWriter, Server, Auth, Logger, ProfileService (+5 more)

### Community 9 - "newTestHandlers"
Cohesion: 0.33
Nodes (15): T, newTestHandlers(), TestCheckUsernameAvailability_NotImplemented(), TestGetGames_NotImplemented(), TestGetProfile_MissingParams(), TestGetProfile_UsernameWithoutPlatform(), TestGetStats_MissingParams(), TestGetStats_PartialParams() (+7 more)

### Community 10 - "Auth"
Cohesion: 0.25
Nodes (6): Browser, Auth, Context, stringToKeys(), Key, Page

### Community 11 - "docs.go"
Cohesion: 0.28
Nodes (12): APIDocs, BodyDoc, buildAPIDocs(), errExample(), Request, okExample(), requestBaseURL(), EndpointDoc (+4 more)

### Community 12 - "NewService"
Cohesion: 0.19
Nodes (11): Cache, Config, GlobalService, Logger, ProfileService, NewService(), T, TestNewService() (+3 more)

### Community 13 - "Endpoints"
Cohesion: 0.17
Nodes (11): API Endpoints Documentation, Base URL, Check Username Availability, Endpoints, Error Responses, Features, Get Game Stats, Get Games List (+3 more)

### Community 14 - "NewService"
Cohesion: 0.20
Nodes (8): Auth, Cache, Config, GlobalService, Logger, NewService(), Client, NewBrowserClient()

### Community 15 - "ProfileService"
Cohesion: 0.22
Nodes (7): ProfileService, Cache, Config, GlobalService, Logger, ProfileService, UserProfile

### Community 16 - "stats/types.go"
Cohesion: 0.20
Nodes (9): Cache, Config, GlobalService, Logger, StatsService, Game, PlayerIdentifier, SpaceIdMapping (+1 more)

### Community 17 - "ReportService"
Cohesion: 0.22
Nodes (7): Context, ReportService, Config, GlobalService, Logger, ReportService, ReportPayload

### Community 18 - "report/service_test.go"
Cohesion: 0.43
Nodes (7): T, TestHandleReport_AllFieldsMissing(), TestHandleReport_MissingDescription(), TestHandleReport_MissingPlatform(), TestHandleReport_MissingProductInstallmentID(), TestHandleReport_MissingReportedUsername(), TestHandleReport_UnsupportedPlatform()

### Community 19 - "stats/service_test.go"
Cohesion: 0.43
Nodes (7): T, TestGame_Fields(), TestGame_JSONRoundtrip(), TestGetStats_TooManyIdentifiers(), TestGetStats_TwentyOneIdentifiers(), TestPlayerIdentifier_Fields(), TestSpaceIdMapping_Fields()

### Community 20 - "GlobalService"
Cohesion: 0.29
Nodes (6): Auth, Cache, Client, Config, GlobalService, Logger

### Community 21 - "NewService"
Cohesion: 0.29
Nodes (6): Cache, Config, GlobalService, Logger, StatsService, NewService()

### Community 22 - "Cache"
Cohesion: 0.33
Nodes (5): CacheErrorResult, Cache, Client, Config, Logger

### Community 23 - "cache_test.go"
Cohesion: 0.53
Nodes (5): T, TestCacheErrorResult(), TestCacheResult_Fields(), TestCacheResult_JSONRoundtrip(), TestErrCacheMiss()

### Community 24 - "NewService"
Cohesion: 0.33
Nodes (5): Config, GlobalService, Logger, ReportService, NewService()

### Community 25 - "global/service_test.go"
Cohesion: 0.60
Nodes (4): T, TestGlobalService_Constants(), TestGlobalService_TypeFields(), TestNewService_NilDeps()

### Community 26 - "logger.go"
Cohesion: 0.60
Nodes (3): getColorForLevel(), levelUpper(), LogMessage()

## Knowledge Gaps
- **34 isolated node(s):** `alexanderthegreat96/ubi-go`, `SuccesfulLoginResponse`, `FailedLoginResponse`, `CacheErrorResult`, `Account` (+29 more)
  These have ≤1 connection - possible missing edges or undocumented components.
- **2 thin communities (<3 nodes) omitted from report** — run `graphify query` to explore isolated nodes.

## Suggested Questions
_Questions this graph is uniquely positioned to answer:_

- **Why does `main()` connect `Config` to `NewServer`?**
  _High betweenness centrality (0.203) - this node is a cross-community bridge._
- **Why does `NewAuth()` connect `Config` to `Auth`, `common_test.go`, `NewService`?**
  _High betweenness centrality (0.159) - this node is a cross-community bridge._
- **Why does `NewServer()` connect `NewServer` to `Config`, `Handlers`?**
  _High betweenness centrality (0.138) - this node is a cross-community bridge._
- **What connects `alexanderthegreat96/ubi-go`, `SuccesfulLoginResponse`, `FailedLoginResponse` to the rest of the system?**
  _34 weakly-connected nodes found - possible documentation gaps or missing edges._
- **Should `Config` be split into smaller, more focused modules?**
  _Cohesion score 0.059743954480796585 - nodes in this community are weakly interconnected._
- **Should `Auth` be split into smaller, more focused modules?**
  _Cohesion score 0.11586452762923351 - nodes in this community are weakly interconnected._
- **Should `UbiGoClient` be split into smaller, more focused modules?**
  _Cohesion score 0.0907258064516129 - nodes in this community are weakly interconnected._