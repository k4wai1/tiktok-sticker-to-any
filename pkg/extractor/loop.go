package extractor

import (
	"math"
)

// LoopInfo describes the exact animation period found by temporal
// autocorrelation.
type LoopInfo struct {
	Found  bool
	Static bool
	T0     float64
	Length float64
	Lag    int
	Frames int
	MAD    float64
	Trim   float64
}

// DetectLoop consumes N consecutively stored 64x64 gray frames. D(L) is the
// mean absolute difference between F_t and F_{t+L}; the first deep local
// minimum is the period (not a multiple of it).
func DetectLoop(data []byte, n, fps int, trim float64) LoopInfo {
	info := LoopInfo{Frames: n, Trim: trim}
	if n < 8 {
		return info
	}
	size := 64 * 64
	frame := func(i int) []byte { return data[i*size : (i+1)*size] }

	consec := 0.0
	for i := 1; i < n; i++ {
		consec += mad(frame(i-1), frame(i))
	}
	consec /= float64(n - 1)
	if consec < 0.8 {
		info.Static = true
		return info
	}

	minLag := int(math.Ceil(0.4 * float64(fps)))
	if minLag < 2 {
		minLag = 2
	}
	maxLag := n / 2
	if maxLag <= minLag {
		return info
	}

	d := make([]float64, maxLag+1)
	for lag := 1; lag <= maxLag; lag++ {
		sum := 0.0
		for t := 0; t+lag < n; t++ {
			sum += mad(frame(t), frame(t+lag))
		}
		d[lag] = sum / float64(n-lag)
	}

	minD := math.MaxFloat64
	for lag := minLag; lag <= maxLag; lag++ {
		if d[lag] < minD {
			minD = d[lag]
		}
	}
	if minD > 30 {
		info.MAD = minD
		return info
	}

	chosen := -1
	for lag := minLag; lag < maxLag; lag++ {
		if d[lag] <= d[lag-1] && d[lag] <= d[lag+1] &&
			d[lag] <= minD*1.20 {
			chosen = lag
			break
		}
	}
	// A true period may sit exactly at N/2 (e.g. a 5.8 s loop in an 11.5 s
	// stable range). There is no lag+1 beyond maxLag, so test that edge
	// explicitly instead of silently dropping the best candidate.
	if chosen < 0 && maxLag >= minLag && d[maxLag] <= d[maxLag-1] && d[maxLag] <= minD*1.20 {
		chosen = maxLag
	}
	if chosen < 0 {
		// Monotonic D(L) means the animation never comes back to a previous
		// pose: there is no exact loop to export.
		info.MAD = minD
		return info
	}

	// Choose the start frame whose loop closure is smoothest.
	bestT, bestMAD := 0, math.MaxFloat64
	for t := 0; t+chosen < n; t++ {
		v := mad(frame(t), frame(t+chosen))
		if v < bestMAD {
			bestMAD, bestT = v, t
		}
	}
	info.Found = true
	info.Lag = chosen
	info.T0 = trim + float64(bestT)/float64(fps)
	info.Length = float64(chosen) / float64(fps)
	return info
}

func mad(a, b []byte) float64 {
	sum := 0
	for i := range a {
		d := int(a[i]) - int(b[i])
		if d < 0 {
			sum -= d
		} else {
			sum += d
		}
	}
	return float64(sum) / float64(len(a))
}
