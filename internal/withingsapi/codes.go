package withingsapi

import (
	"encoding/json"
)

var sleepStateNames = map[int]string{
	0: "awake", 1: "light", 2: "deep", 3: "rem", 4: "manual", 5: "unspecified", 15: "out_of_bed",
}

var sleepModelTypes = map[int]string{16: "tracker", 32: "sleep_monitor"}

var afibNames = map[int]string{0: "negative", 1: "positive", 2: "inconclusive"}

var afibDetailNames = map[int]string{
	-1: "not_processed", 0: "negative", 1: "positive", 2: "inconclusive", 5: "noise", 6: "low_heart_rate",
	7: "high_heart_rate", 9: "negative_normal_hr", 10: "negative_high_hr", 11: "positive_normal_hr",
	12: "positive_high_hr", 13: "no_diagnosis",
}

var brandNames = map[int]string{1: "withings", 18: "external"}

var nightEventNames = map[int]string{
	1: "got_in_bed", 2: "fell_asleep", 3: "woke_up", 4: "got_out_of_bed",
	5: "manual_asleep_start", 6: "manual_awake_start",
}

func codeName(names map[int]string, code any) string {
	n, isNumber := code.(json.Number)
	if !isNumber {
		return ""
	}
	whole, err := n.Int64()
	if err != nil {
		return ""
	}
	return names[int(whole)]
}
