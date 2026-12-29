package global

import "time"

const (
	ubisoftAppId   = "f35adcb5-1911-440c-b1c9-48fdc1701c68"
	ubiServicesUrl = "https://public-ubiservices.ubi.com"
)

const (
	// Only GETs are retried, and only after a network error or a 502/503/504.
	maxAttempts    = 3
	retryBaseDelay = 250 * time.Millisecond

	// requestBudget covers all attempts of one request, but not a login.
	requestBudget = 25 * time.Second

	maxResponseBytes = 10 << 20
	maxLoggedBody    = 2 << 10

	// The breaker opens after this many consecutive requests Ubisoft could not
	// answer. A Retry-After from Ubisoft can keep it open longer, up to the max.
	breakerThreshold = 3
	breakerOpenFor   = 30 * time.Second
	breakerMaxOpen   = 10 * time.Minute
)
