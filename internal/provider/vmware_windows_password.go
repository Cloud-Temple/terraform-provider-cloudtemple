package provider

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Match the Compute API's explicit list, not all Unicode punctuation or symbols.
// The dollar sign is included explicitly; other currency symbols do not count.
const windowsPasswordSpecialCharacters = "-!\"#$%&'()*,./:;?@[]^_`{|}~+<=>\\"

func validateWindowsPassword(value interface{}, key string) ([]string, []error) {
	password := value.(string)
	var errors []error
	if utf8.RuneCountInString(password) < 8 {
		errors = append(errors, fmt.Errorf("%s must contain at least 8 characters", key))
	}

	var categories [5]bool
	for _, character := range password {
		switch {
		case unicode.IsUpper(character):
			categories[0] = true
		case unicode.IsLower(character):
			categories[1] = true
		case character >= '0' && character <= '9':
			categories[2] = true
		case strings.ContainsRune(windowsPasswordSpecialCharacters, character):
			categories[3] = true
		case unicode.IsLetter(character) && !unicode.IsTitle(character):
			categories[4] = true
		}
	}
	count := 0
	for _, present := range categories {
		if present {
			count++
		}
	}
	if count < 3 {
		errors = append(errors, fmt.Errorf("%s must contain characters from at least 3 of these 5 categories: uppercase letters, lowercase letters, digits 0-9, the documented special characters, and letters without case", key))
	}
	lowercase := strings.ToLower(password)
	if strings.Contains(lowercase, "administrator") || strings.Contains(lowercase, "administrateur") {
		errors = append(errors, fmt.Errorf("%s must not contain administrator or administrateur (case-insensitive)", key))
	}
	// Never interpolate the password: diagnostics can be printed despite Sensitive.
	return nil, errors
}
