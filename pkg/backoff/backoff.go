package backoff

import "time"

func Exponential(failures int, initial, maximum time.Duration) time.Duration {
	delay := initial
	for i := 0; i < failures && delay < maximum; i++ {
		if delay > maximum/2 {
			return maximum
		}

		delay *= 2
	}

	return delay
}
