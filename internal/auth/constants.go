package auth

import "time"

const (
	loginPlatFormUrl       = "https://public-ubiservices.ubi.com/v3/profiles/sessions"
	defaultPlatformType    = "uplay"
	defaultUserAgent       = "Mozilla/5.0 (compatible; Go-Client/1.0)"
	configPath             = "config/ubisoft.json"
	userCachePath          = "caching/ubisoft-user.json"
	dataDomeCookiePath     = "caching/datadome.json"
	ubisoftAppId           = "f35adcb5-1911-440c-b1c9-48fdc1701c68"
	ubisoftAccountCacheKey = "ubi-account"
	dataDomeCookieCacheKey = "datadome-cookie"
	ticketPrefix           = "Ubi_v1 t="
	sessionTTL             = 300
	rememberMeTTL          = 30 * 24 * 60 * 60 // 30 days
	renewCooldown          = time.Minute
	dataDomeCookieTTL      = 1800 // 30 minutes

	expiryMargin     = time.Minute      // sessions count as expired this long before they are
	renewMargin      = 30 * time.Minute // renew this long before that; less for short-lived tickets
	maintainInterval = 30 * time.Second // also how fast an import is noticed without traffic

	backoffBase   = time.Minute
	backoffMax    = 30 * time.Minute
	maxRetryAfter = 24 * time.Hour // guards against nonsense values

	refreshTimeout  = 20 * time.Second
	callerWait      = 10 * time.Second // requests wait this long, from the start of a login
	loginRunTimeout = 3 * time.Minute  // for all accounts together
)
