package adapters

func NonEmpty(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
