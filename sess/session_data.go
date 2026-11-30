package sess

type session_data struct {
	Keys		map[string]any	`json:"keys"`
	Csrf_token	string			`json:"csrf_token"`
}

func (d session_data) copy() session_data {
	copied := make(map[string]any, len(d.Keys))
	for k, v := range d.Keys {
		copied[k] = v
	}
	d.Keys = copied
	return d
}