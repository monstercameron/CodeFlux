package planning

import "errors"

// ResolveInterfaceChoices is the coordinator-owned production transition that
// binds implementation choices only after execution and independent
// verification nodes exist. A provider cannot manufacture those authorities.
func ResolveInterfaceChoices(graph Graph, resolutions []InterfaceChoiceResolution) (Graph, error) {
	if err := graph.Validate(); err != nil {
		return Graph{}, err
	}
	if len(resolutions) == 0 {
		return Graph{}, errors.New("no interface choice resolutions supplied")
	}
	resolved := graph
	resolved.Revision++
	resolved.InterfaceResolutions = append(append([]InterfaceChoiceResolution(nil), graph.InterfaceResolutions...), resolutions...)
	if err := resolved.Validate(); err != nil {
		return Graph{}, err
	}
	return resolved, nil
}
