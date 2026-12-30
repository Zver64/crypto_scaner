// Package talib exposes the functions of ta-lib.github.io/go, the official
// TA-Lib in pure Go, as indicator implementations through one generic adapter.
//
// functions_gen.go is generated from the function metadata the library embeds.
// To upgrade TA-Lib, update the module and run `make generate-backend`.
package talib

//go:generate go run ./gen
