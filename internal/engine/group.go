package engine

// WorstPerCurve keeps, per curve, the highest reading among the sensors
// that feed it. Sensors absent from sensorCurve are ignored.
func WorstPerCurve(readings map[string]int, sensorCurve map[string]string) map[string]int {
	worst := make(map[string]int)
	for sensorName, value := range readings {
		curveName, ok := sensorCurve[sensorName]
		if !ok {
			continue
		}
		if current, exists := worst[curveName]; !exists || value > current {
			worst[curveName] = value
		}
	}
	return worst
}
