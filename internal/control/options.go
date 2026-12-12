package control

// FormOptions is what a create form may offer: the allowed images, each size
// and the defaults create_workspace applies.
type FormOptions struct {
	Images      []string     `json:"images"`
	Sizes       []SizeOption `json:"sizes"`
	DefaultSize string       `json:"defaultSize"`
	Disk        string       `json:"disk"`
	// RemoteControl names the harnesses create_workspace's remoteControl accepts.
	RemoteControl []string `json:"remoteControl"`
}

// SizeOption is one size: its limits, which quota counts, and its requests.
type SizeOption struct {
	Name     string  `json:"name"`
	CPU      string  `json:"cpu"`
	Memory   string  `json:"memory"`
	Requests Amounts `json:"requests"`
	GPU      int64   `json:"gpu"`
}

func (c Config) FormOptions() FormOptions {
	sizes := make([]SizeOption, 0, len(c.Sizes))
	for _, name := range c.SizeNames() {
		s := c.Sizes[name]
		sizes = append(sizes, SizeOption{Name: name, CPU: s.Limits.CPU.String(), Memory: s.Limits.Memory.String(), Requests: amounts(s.Requests), GPU: s.GPU})
	}
	return FormOptions{Images: c.Images.Allowed, Sizes: sizes, DefaultSize: c.DefaultSize, Disk: c.Disk.String(), RemoteControl: harnessNames(harnesses)}
}
