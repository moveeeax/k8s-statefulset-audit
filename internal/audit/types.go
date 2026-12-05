package audit

import "gopkg.in/yaml.v3"

type objectMeta struct {
	Name      string            `yaml:"name"`
	Namespace string            `yaml:"namespace"`
	Labels    map[string]string `yaml:"labels"`
}

type selectorRequirement struct {
	Key      string   `yaml:"key"`
	Operator string   `yaml:"operator"`
	Values   []string `yaml:"values"`
}

type labelSelector struct {
	MatchLabels      map[string]string     `yaml:"matchLabels"`
	MatchExpressions []selectorRequirement `yaml:"matchExpressions"`
}

func (s labelSelector) empty() bool {
	return len(s.MatchLabels) == 0 && len(s.MatchExpressions) == 0
}

// matches reports whether labels satisfy every term of the selector. An empty
// selector matches nothing here on purpose: a PodDisruptionBudget with no
// selector is a configuration mistake, not a budget that covers every pod.
func (s labelSelector) matches(labels map[string]string) bool {
	if s.empty() {
		return false
	}
	for k, v := range s.MatchLabels {
		if labels[k] != v {
			return false
		}
	}
	for _, req := range s.MatchExpressions {
		val, present := labels[req.Key]
		switch req.Operator {
		case "In":
			if !present || !contains(req.Values, val) {
				return false
			}
		case "NotIn":
			if present && contains(req.Values, val) {
				return false
			}
		case "Exists":
			if !present {
				return false
			}
		case "DoesNotExist":
			if present {
				return false
			}
		default:
			// An operator we do not understand cannot be proven to match.
			return false
		}
	}
	return true
}

func contains(haystack []string, needle string) bool {
	for _, h := range haystack {
		if h == needle {
			return true
		}
	}
	return false
}

type probe struct {
	InitialDelaySeconds int `yaml:"initialDelaySeconds"`
}

type resourceList struct {
	CPU    string `yaml:"cpu"`
	Memory string `yaml:"memory"`
}

func (r resourceList) empty() bool { return r.CPU == "" && r.Memory == "" }

type resources struct {
	Requests resourceList `yaml:"requests"`
	Limits   resourceList `yaml:"limits"`
}

type volumeMount struct {
	Name      string `yaml:"name"`
	MountPath string `yaml:"mountPath"`
}

type container struct {
	Name           string        `yaml:"name"`
	Image          string        `yaml:"image"`
	ReadinessProbe *probe        `yaml:"readinessProbe"`
	LivenessProbe  *probe        `yaml:"livenessProbe"`
	Resources      resources     `yaml:"resources"`
	VolumeMounts   []volumeMount `yaml:"volumeMounts"`
}

type volume struct {
	Name                  string    `yaml:"name"`
	EmptyDir              yaml.Node `yaml:"emptyDir"`
	PersistentVolumeClaim yaml.Node `yaml:"persistentVolumeClaim"`
}

// present reports whether the key was actually in the YAML. A zero yaml.Node
// means absent, which is different from `emptyDir: {}` (an empty mapping).
func present(n yaml.Node) bool { return n.Kind != 0 }

type podSpec struct {
	Containers                    []container `yaml:"containers"`
	InitContainers                []container `yaml:"initContainers"`
	TerminationGracePeriodSeconds *int64      `yaml:"terminationGracePeriodSeconds"`
	Volumes                       []volume    `yaml:"volumes"`
}

type podTemplate struct {
	Metadata objectMeta `yaml:"metadata"`
	Spec     podSpec    `yaml:"spec"`
}

type rollingUpdate struct {
	Partition *int `yaml:"partition"`
}

type updateStrategy struct {
	Type          string         `yaml:"type"`
	RollingUpdate *rollingUpdate `yaml:"rollingUpdate"`
}

type volumeClaimTemplate struct {
	Metadata objectMeta `yaml:"metadata"`
}

type statefulSetSpec struct {
	Replicas             *int                  `yaml:"replicas"`
	ServiceName          string                `yaml:"serviceName"`
	PodManagementPolicy  string                `yaml:"podManagementPolicy"`
	UpdateStrategy       updateStrategy        `yaml:"updateStrategy"`
	Selector             labelSelector         `yaml:"selector"`
	Template             podTemplate           `yaml:"template"`
	VolumeClaimTemplates []volumeClaimTemplate `yaml:"volumeClaimTemplates"`
}

// StatefulSet is the subset of the apps/v1 StatefulSet this tool reasons about.
type StatefulSet struct {
	Metadata objectMeta      `yaml:"metadata"`
	Spec     statefulSetSpec `yaml:"spec"`

	Source string `yaml:"-"`
}

func (s StatefulSet) replicas() int {
	if s.Spec.Replicas == nil {
		return 1 // Kubernetes default.
	}
	return *s.Spec.Replicas
}

// podLabels are the labels a controller-created pod will carry. The pod
// template wins; the selector is the fallback, since a template without labels
// would be rejected by the API server anyway.
func (s StatefulSet) podLabels() map[string]string {
	if len(s.Spec.Template.Metadata.Labels) > 0 {
		return s.Spec.Template.Metadata.Labels
	}
	return s.Spec.Selector.MatchLabels
}

type serviceSpec struct {
	ClusterIP string            `yaml:"clusterIP"`
	Type      string            `yaml:"type"`
	Selector  map[string]string `yaml:"selector"`
}

// Service is the subset of a v1 Service needed to decide whether it is headless.
type Service struct {
	Metadata objectMeta  `yaml:"metadata"`
	Spec     serviceSpec `yaml:"spec"`

	Source string `yaml:"-"`
}

func (s Service) headless() bool { return s.Spec.ClusterIP == "None" }

type pdbSpec struct {
	Selector labelSelector `yaml:"selector"`
	// minAvailable and maxUnavailable are IntOrString in the API; this tool
	// only cares that a budget selects the pods at all, so they stay untyped.
	MinAvailable   any `yaml:"minAvailable"`
	MaxUnavailable any `yaml:"maxUnavailable"`
}

// PodDisruptionBudget is the subset of a policy/v1 PDB needed for coverage.
type PodDisruptionBudget struct {
	Metadata objectMeta `yaml:"metadata"`
	Spec     pdbSpec    `yaml:"spec"`

	Source string `yaml:"-"`
}

// Inventory is everything parsed out of the input manifests.
type Inventory struct {
	StatefulSets []StatefulSet
	Services     []Service
	PDBs         []PodDisruptionBudget

	// FilesRead is the number of YAML files that parsed without error.
	FilesRead int
}

func namespaceOf(m objectMeta) string {
	if m.Namespace == "" {
		return "default"
	}
	return m.Namespace
}
