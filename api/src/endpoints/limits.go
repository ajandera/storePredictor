package endpoints

import (
	"main/utils"
	"time"
)

// emailLimiter limits emails (supplier orders, shared reports) one account can send.
var emailLimiter = utils.NewRateLimiter(30, time.Hour)
