package engine

import (
	"sort"
)

// ANALYSE : Calcul linéaire de pente O(n log n) dû au tri des clés. Arithmétique 100% entière pour éviter les dérives de flottants.
/* @description : Détermine le pourcentage PWM (vitesse des ventilateurs) optimal en fonction d'une température lue, via une interpolation linéaire basée sur une courbe de consigne définie dans la configuration.
/* @param value : int - La température actuelle lue par les sondes.
/* @param curve : map[int]int - La courbe de configuration liant un palier de température (clé) à un % PWM (valeur).
/* @side_effects : Aucun
/* @throws : Aucune
/* @output pwm_percentage : int - Le pourcentage de vitesse PWM calculé (entre 0 et 100).
*/
func Interpolate(value int, curve map[int]int) int {
	if len(curve) == 0 {
		return 0 // No curve defined
	}

	// Extract sorted temperatures from the curve keys
	temps := make([]int, 0, len(curve))
	for t := range curve {
		temps = append(temps, t)
	}
	sort.Ints(temps)

	if len(temps) == 1 {
		return curve[temps[0]]
	}

	// Comportement Hors-Limite (Extrapolation): If value is below the first point, use the first PWM.
	if value <= temps[0] {
		return curve[temps[0]]
	}

	// If value is above the last point, use the last PWM.
	if value >= temps[len(temps)-1] {
		return curve[temps[len(temps)-1]]
	}

	// Find the two points for interpolation
	var x1, y1, x2, y2 int
	for i := 0; i < len(temps)-1; i++ {
		if value >= temps[i] && value <= temps[i+1] {
			x1 = temps[i]
			y1 = curve[temps[i]]
			x2 = temps[i+1]
			y2 = curve[temps[i+1]]
			break
		}
	}

	// Linear interpolation formula: y = y1 + ((x - x1) * (y2 - y1)) / (x2 - x1)
	// Using integer arithmetic.
	if x2 == x1 { // Avoid division by zero if two points have the same temperature
		return y1
	}
	return y1 + ((value-x1)*(y2-y1))/(x2-x1)
}

// ANALYSE : Comparaison binaire O(1).
/* @description : Fonction utilitaire pour sélectionner la valeur la plus haute entre deux entiers. Utile pour l'arbitrage entre les différents signaux PWM calculés (CPU, Disk, Exhaust).
/* @param a : int - Première valeur entière à comparer.
/* @param b : int - Deuxième valeur entière à comparer.
/* @side_effects : Aucun
/* @throws : Aucune
/* @output max_value : int - Le nombre le plus grand des deux.
*/
func Max(a, b int) int {
	if a > b {
		return a
	}
	return b
}
