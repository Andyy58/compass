// Package parseerr deliberately holds a parse error: the function below is missing its closing brace.
package parseerr

// Run never closes its body.
func Run() int {
	return 1
