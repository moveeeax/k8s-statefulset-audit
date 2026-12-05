package audit

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

type typeMeta struct {
	APIVersion string `yaml:"apiVersion"`
	Kind       string `yaml:"kind"`
}

// Load reads manifests from a comma-separated list of files and directories.
// Directories are walked for *.yaml and *.yml; every file may hold multiple
// YAML documents.
func Load(from string) (*Inventory, error) {
	paths, err := expand(from)
	if err != nil {
		return nil, err
	}
	if len(paths) == 0 {
		return nil, fmt.Errorf("no .yaml or .yml files found under %q", from)
	}

	inv := &Inventory{}
	for _, p := range paths {
		if err := loadFile(p, inv); err != nil {
			return nil, err
		}
		inv.FilesRead++
	}
	return inv, nil
}

func expand(from string) ([]string, error) {
	var out []string
	seen := map[string]bool{}

	for _, raw := range strings.Split(from, ",") {
		root := strings.TrimSpace(raw)
		if root == "" {
			continue
		}
		info, err := os.Stat(root)
		if err != nil {
			return nil, fmt.Errorf("cannot read %q: %w", root, err)
		}
		if !info.IsDir() {
			if !seen[root] {
				seen[root] = true
				out = append(out, root)
			}
			continue
		}
		err = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				// Skip the usual noise directories rather than parsing them.
				if name := d.Name(); name != "." && (name == ".git" || name == "vendor" || name == "node_modules") {
					return fs.SkipDir
				}
				return nil
			}
			if !isYAML(path) || seen[path] {
				return nil
			}
			seen[path] = true
			out = append(out, path)
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}

func isYAML(path string) bool {
	ext := strings.ToLower(filepath.Ext(path))
	return ext == ".yaml" || ext == ".yml"
}

func loadFile(path string, inv *Inventory) error {
	f, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("cannot open %q: %w", path, err)
	}
	defer f.Close()

	dec := yaml.NewDecoder(f)
	for i := 0; ; i++ {
		var node yaml.Node
		err := dec.Decode(&node)
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("%s: document %d: %w", path, i+1, err)
		}
		// `---` with nothing after it decodes to a zero node.
		if node.Kind == 0 {
			continue
		}
		if err := dispatch(path, &node, inv); err != nil {
			return err
		}
	}
}

func dispatch(path string, node *yaml.Node, inv *Inventory) error {
	var tm typeMeta
	if err := node.Decode(&tm); err != nil {
		// A document that is not a mapping is not a Kubernetes object.
		return nil
	}

	switch tm.Kind {
	case "StatefulSet":
		var sts StatefulSet
		if err := node.Decode(&sts); err != nil {
			return fmt.Errorf("%s: StatefulSet: %w", path, err)
		}
		sts.Source = path
		inv.StatefulSets = append(inv.StatefulSets, sts)
	case "Service":
		var svc Service
		if err := node.Decode(&svc); err != nil {
			return fmt.Errorf("%s: Service: %w", path, err)
		}
		svc.Source = path
		inv.Services = append(inv.Services, svc)
	case "PodDisruptionBudget":
		var pdb PodDisruptionBudget
		if err := node.Decode(&pdb); err != nil {
			return fmt.Errorf("%s: PodDisruptionBudget: %w", path, err)
		}
		pdb.Source = path
		inv.PDBs = append(inv.PDBs, pdb)
	case "List":
		var list struct {
			Items []yaml.Node `yaml:"items"`
		}
		if err := node.Decode(&list); err != nil {
			return nil
		}
		for i := range list.Items {
			if err := dispatch(path, &list.Items[i], inv); err != nil {
				return err
			}
		}
	}
	return nil
}
