package template

// fakeValues is a map-backed Values. Header keys must be lower-cased, as the
// Data Plane adapter will provide them.
type fakeValues struct {
	path   map[string]string
	query  map[string]string
	header map[string]string
}

func (f fakeValues) PathParam(name string) (string, bool) {
	v, ok := f.path[name]
	return v, ok
}

func (f fakeValues) FirstQuery(name string) (string, bool) {
	v, ok := f.query[name]
	return v, ok
}

func (f fakeValues) FirstHeader(lowerName string) (string, bool) {
	v, ok := f.header[lowerName]
	return v, ok
}
