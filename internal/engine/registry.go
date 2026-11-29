package engine

// Registry holds the game engines registered at server startup.
type Registry struct {
	engines map[string]GameEngine
}

// Register makes rules available under their game ID.
func (r *Registry) Register(rules GameEngine) {
	if r.engines == nil {
		r.engines = make(map[string]GameEngine)
	}
	r.engines[rules.ID()] = rules
}

// Lookup returns the engine for a registered game ID, or nil.
func (r *Registry) Lookup(id string) GameEngine { return r.engines[id] }
