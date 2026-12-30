//go:build !race

package netconn

import "time"

const mostTime = 200 * time.Millisecond
