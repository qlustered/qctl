package api

// markedValidValueYAML is MarkedValidValueSchema with yaml tags. The struct
// conversion in MarshalYAML stops compiling if the two field sets diverge.
type markedValidValueYAML struct {
	Form  MarkedValidValueSchemaForm `yaml:"form"`
	Value string                     `yaml:"value"`
}

// MarshalYAML encodes m under its JSON keys.
func (m MarkedValidValueSchema) MarshalYAML() (any, error) {
	return markedValidValueYAML(m), nil
}
