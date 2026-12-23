package profile

import "github.com/jinhuang712/gotato/models"

// Catalog is what a stored definition may name: the models, Tools and ToolSets
// the service's code offers. A stored AgentProfile selects from it and never
// adds to it, so a row in a database cannot give an Agent a Tool the code does
// not hold. A Tool is named by its Spec ID and a ToolSet by its Spec Name.
//
// A Catalog is built once, by NewCatalog, and read by many; it changes no more.
// The zero value, and a nil *Catalog, hold nothing.
type Catalog struct {
	models   map[string]models.Model
	tools    map[string]models.Tool
	toolSets map[string]models.ToolSet
}

// NewCatalog builds a Catalog from the models by name, the Tools and the
// ToolSets. It refuses a nil model, Tool or ToolSet, an empty name, and a name
// that two Tools, or two ToolSets, share.
func NewCatalog(byName map[string]models.Model, tools []models.Tool, toolSets []models.ToolSet) (*Catalog, error) {
	c := &Catalog{models: map[string]models.Model{}, tools: map[string]models.Tool{}, toolSets: map[string]models.ToolSet{}}
	if err := c.addModels(byName); err != nil {
		return nil, err
	}
	if err := c.addTools(tools); err != nil {
		return nil, err
	}
	if err := c.addToolSets(toolSets); err != nil {
		return nil, err
	}
	return c, nil
}

// addModels adds the models by name, and refuses an empty name or a nil model.
func (c *Catalog) addModels(byName map[string]models.Model) error {
	for name, model := range byName {
		if name == "" || model == nil {
			return invalidf("Catalog model %q is empty or nil", name)
		}
		c.models[name] = model
	}
	return nil
}

// addTools adds the Tools by ID, and refuses a nil Tool and an ID that is empty or taken.
func (c *Catalog) addTools(tools []models.Tool) error {
	for _, tool := range tools {
		if tool == nil {
			return invalidf("Catalog holds a nil Tool")
		}
		id := tool.Spec().ID
		if _, dup := c.tools[id]; id == "" || dup {
			return invalidf("Catalog Tool ID %q is empty or taken", id)
		}
		c.tools[id] = tool
	}
	return nil
}

// addToolSets adds the ToolSets by name, and refuses a nil ToolSet and a name
// that is empty or taken.
func (c *Catalog) addToolSets(toolSets []models.ToolSet) error {
	for _, set := range toolSets {
		if set == nil {
			return invalidf("Catalog holds a nil ToolSet")
		}
		name := set.Spec().Name
		if _, dup := c.toolSets[name]; name == "" || dup {
			return invalidf("Catalog ToolSet name %q is empty or taken", name)
		}
		c.toolSets[name] = set
	}
	return nil
}

// orEmpty is c, or a Catalog that holds nothing when c is nil.
func (c *Catalog) orEmpty() *Catalog {
	if c == nil {
		return &Catalog{}
	}
	return c
}

// modelNamed returns the model of that name, or an *unknownNameError.
func (c *Catalog) modelNamed(name string) (models.Model, error) {
	return named(c.orEmpty().models, kindModel, name)
}

// toolNamed returns the Tool with that ID, or an *unknownNameError.
func (c *Catalog) toolNamed(id string) (models.Tool, error) {
	return named(c.orEmpty().tools, kindTool, id)
}

// toolSetNamed returns the ToolSet with that name, or an *unknownNameError.
func (c *Catalog) toolSetNamed(name string) (models.ToolSet, error) {
	return named(c.orEmpty().toolSets, kindToolSet, name)
}

// named is what byName holds under name, or an *unknownNameError of kind.
func named[T any](byName map[string]T, kind, name string) (T, error) {
	found, ok := byName[name]
	if !ok {
		return found, &unknownNameError{Kind: kind, Name: name}
	}
	return found, nil
}
