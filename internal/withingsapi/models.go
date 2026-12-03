package withingsapi

import (
	"encoding/json"
	"strconv"
)

var modelNames = map[int]string{
	1: "Withings WBS01", 2: "WS30", 3: "Kid Scale",
	4: "Smart Body Analyzer", 5: "Body+", 6: "Body Cardio",
	7: "Body", 9: "Body Pro", 10: "Body Scan",
	11: "WBS10", 12: "WBS11", 13: "Body+",
	17: "Body Pro 2", 18: "Body Comp", 20: "BodyFit", 21: "Smart Baby Monitor",
	22: "Withings Home", 41: "Withings Blood Pressure Monitor V1", 42: "Withings Blood Pressure Monitor V2",
	43: "Withings Blood Pressure Monitor V3", 44: "BPM Core", 45: "BPM Connect",
	46: "BPM Connect Pro", 47: "BPM Pro 2", 48: "BPM Vision",
	49: "WPM09", 51: "Pulse", 52: "Activite",
	53: "Activite (Pop, Steel)", 54: "Withings Go", 55: "Activite Steel HR",
	58: "Pulse HR", 59: "Activite Steel HR Sport Edition", 60: "Aura Dock",
	61: "Aura Sensor", 62: "Aura Dock", 63: "Aura Sensor V2",
	70: "Thermo", 71: "BeamO", 90: "Move",
	91: "Move ECG", 92: "Move ECG", 93: "ScanWatch",
	94: "ScanWatch 2", 95: "ScanWatch Light", 100: "WUP01",
	102: "WPA02", 1051: "iOS step tracker", 1052: "iOS step tracker",
	1053: "Android step tracker", 1054: "Android step tracker", 1055: "GoogleFit tracker",
	1056: "Samsung Health tracker", 1057: "HealthKit step iPhone tracker", 1058: "HealthKit step Apple Watch tracker",
	1059: "HealthKit other step tracker", 1060: "Google Health Connect", 1061: "iGlucose Plus",
	1062: "Huawei tracker", 1063: "Lingo Sensor", 1064: "Health Assistant",
	1065: "iGlucose Essential", 1066: "iPulse OX",
}

func ModelName(id any) string {
	switch v := id.(type) {
	case int:
		return modelNames[v]
	case json.Number:
		return modelNameOf(v.String())
	case string:
		return modelNameOf(v)
	}
	return ""
}

func modelNameOf(digits string) string {
	n, err := strconv.Atoi(digits)
	if err != nil {
		return ""
	}
	return modelNames[n]
}
