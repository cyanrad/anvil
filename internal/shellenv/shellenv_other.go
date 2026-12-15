//go:build !darwin

package shellenv

// ImportLoginPath is a no-op off macOS, where GUI apps already inherit the user's PATH.
func ImportLoginPath() {}
