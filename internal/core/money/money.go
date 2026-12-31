// Package money calculates with amounts in whole cents.
package money

// Percent returns a part of an amount, rounded to whole cents. Half a cent goes up, away from zero.
func Percent(cents, percent int64) int64 {
	half := int64(50)
	if cents*percent < 0 {
		half = -50
	}
	return (cents*percent + half) / 100
}
