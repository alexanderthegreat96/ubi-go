package auth

import (
	"alexanderthegreat96/ubi-go/internal/cache"
	"alexanderthegreat96/ubi-go/internal/config"
	"context"
	"log"
	"net/http"
	"sync"
	"time"
)

// this is what's supposed to be stored locally
// or in redis
type UserData struct {
	PlatformType                  string `json:"platformType"`
	Ticket                        string `json:"ticket"`
	TwoFactorAuthenticationTicket string `json:"twoFactorAuthenticationTicket"`
	SessionId                     string `json:"sessionId"`
	SessionKey                    string `json:"sessionKey"`
	ProfileId                     string `json:"profileId"`
	UserId                        string `json:"userId"`
	NameOnPlatform                string `json:"nameOnPlatform"`
	Environment                   string `json:"environment"`
	Expiration                    string `json:"expiration"`
	SpaceId                       string `json:"spaceId"`
	RememberMeTicket              string `json:"rememberMeTicket"`
}

// ubisoft responses

type SuccesfulLoginResponse struct{}

type FailedLoginResponse struct{}

// dataDomeCookieFile is the on-disk format for the cached DataDome cookie.
type dataDomeCookieFile struct {
	Value   string    `json:"value"`
	Expires time.Time `json:"expires"`
}

// auth related

type Auth struct {
	logger         *log.Logger
	cache          *cache.Cache
	config         *config.Config
	UserData       UserData     // use session/setSession once requests are being served
	sessionSince   time.Time    // when the current ticket was loaded
	dataMu         sync.RWMutex // guards UserData and sessionSince
	client         *http.Client
	userAgent      string
	dataDomeCookie string

	// stateMu guards the fields below. It is only held briefly, never during a
	// login. Take it before dataMu, not after.
	stateMu     sync.Mutex
	run         *loginRun       // the login or renewal in progress, nil when idle
	login       backoff         // after failed logins
	renew       backoff         // after failed early renewals, which don't hold up logins
	lastRenewal time.Time       // last login caused by RenewSession
	refused     map[string]bool // rememberMeTickets Ubisoft refused for good
	fileSeen    fileStamp       // last version of the session file read or written here
	fileKnown   bool            // fileSeen is set

	browserLogins func(context.Context) error // replaced in tests; nil means loginWithBrowser
}
