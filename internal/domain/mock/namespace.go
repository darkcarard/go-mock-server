package mock

// Namespace is an isolated group of mocks: 1 to 63 characters made of
// lowercase letters, digits and '-', starting and ending with a letter or
// digit.
type Namespace string

// DefaultNamespace is the namespace of a mock that declares none.
const DefaultNamespace Namespace = "default"

const maxNamespaceLength = 63

// ParseNamespace validates a namespace. A nil s means the definition declares
// no namespace and yields DefaultNamespace; an empty string is invalid. On
// failure it returns a FieldError on the namespace field, so callers can
// collect every failure of a definition.
func ParseNamespace(s *string) (Namespace, *FieldError) {
	if s == nil {
		return DefaultNamespace, nil
	}
	if !isValidNamespace(*s) {
		return "", &FieldError{
			Field:  "namespace",
			Reason: "must be 1 to 63 characters of lowercase letters, digits and '-', starting and ending with a letter or digit",
		}
	}
	return Namespace(*s), nil
}

func isValidNamespace(s string) bool {
	if len(s) == 0 || len(s) > maxNamespaceLength {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		alnum := c >= 'a' && c <= 'z' || c >= '0' && c <= '9'
		if alnum {
			continue
		}
		if c != '-' || i == 0 || i == len(s)-1 {
			return false
		}
	}
	return true
}
