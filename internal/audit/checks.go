package audit

import (
	"fmt"
	"sort"
)

// Check is one rule applied to one StatefulSet with the rest of the inventory
// available for cross-object questions (does a headless Service exist, is
// there a PDB that selects these pods).
type Check struct {
	ID       string
	Severity Severity
	Summary  string
	run      func(StatefulSet, *Inventory) *Finding
}

// Checks is the full rule set, in report order.
var Checks = []Check{
	{
		ID:       "missing-headless-service",
		Severity: SeverityHigh,
		Summary:  "spec.serviceName points at no Service, or at a Service that is not headless",
		run:      checkHeadlessService,
	},
	{
		ID:       "ondelete-strategy",
		Severity: SeverityHigh,
		Summary:  "updateStrategy.type is OnDelete, so a rollout never completes on its own",
		run:      checkOnDelete,
	},
	{
		ID:       "no-pdb",
		Severity: SeverityHigh,
		Summary:  "no PodDisruptionBudget selects these pods",
		run:      checkNoPDB,
	},
	{
		ID:       "single-replica",
		Severity: SeverityHigh,
		Summary:  "a stateful workload with one replica has no redundancy",
		run:      checkSingleReplica,
	},
	{
		ID:       "missing-readiness-probe",
		Severity: SeverityMedium,
		Summary:  "no readinessProbe, so the ordered rollout treats a starting pod as ready",
		run:      checkReadinessProbe,
	},
	{
		ID:       "parallel-pod-management",
		Severity: SeverityMedium,
		Summary:  "podManagementPolicy is Parallel, which discards the ordering guarantee",
		run:      checkParallelPodManagement,
	},
	{
		ID:       "no-volume-claim-templates",
		Severity: SeverityMedium,
		Summary:  "no persistent storage at all; this probably wanted a Deployment",
		run:      checkNoVolumeClaimTemplates,
	},
	{
		ID:       "partition-left-set",
		Severity: SeverityMedium,
		Summary:  "rollingUpdate.partition is above zero, pinning lower ordinals to the old image",
		run:      checkPartition,
	},
	{
		ID:       "missing-resource-requests",
		Severity: SeverityLow,
		Summary:  "a container has no resource requests, so the scheduler is guessing",
		run:      checkResourceRequests,
	},
	{
		ID:       "default-termination-grace",
		Severity: SeverityLow,
		Summary:  "terminationGracePeriodSeconds is the 30s default; a stateful process needs time to flush",
		run:      checkTerminationGrace,
	},
}

// CheckIDs returns every known check id, sorted.
func CheckIDs() []string {
	ids := make([]string, 0, len(Checks))
	for _, c := range Checks {
		ids = append(ids, c.ID)
	}
	sort.Strings(ids)
	return ids
}

func checkHeadlessService(sts StatefulSet, inv *Inventory) *Finding {
	name := sts.Spec.ServiceName
	ns := namespaceOf(sts.Metadata)

	if name == "" {
		f := newFinding("missing-headless-service", SeverityHigh, sts,
			"spec.serviceName is empty, so pod DNS names never resolve",
			"add a headless Service (clusterIP: None) and set spec.serviceName to its name")
		return &f
	}

	for _, svc := range inv.Services {
		if svc.Metadata.Name != name || namespaceOf(svc.Metadata) != ns {
			continue
		}
		if svc.headless() {
			return nil
		}
		f := newFinding("missing-headless-service", SeverityHigh, sts,
			fmt.Sprintf("spec.serviceName %q resolves to a Service with clusterIP %q, not a headless Service", name, clusterIPOrDefault(svc)),
			fmt.Sprintf("set clusterIP: None on Service %q, or point serviceName at a separate headless Service", name))
		return &f
	}

	f := newFinding("missing-headless-service", SeverityHigh, sts,
		fmt.Sprintf("spec.serviceName %q names no Service in the input", name),
		fmt.Sprintf("add a Service named %q with clusterIP: None in namespace %q", name, ns))
	return &f
}

func clusterIPOrDefault(svc Service) string {
	if svc.Spec.ClusterIP == "" {
		return "<allocated>"
	}
	return svc.Spec.ClusterIP
}

func checkOnDelete(sts StatefulSet, _ *Inventory) *Finding {
	if sts.Spec.UpdateStrategy.Type != "OnDelete" {
		return nil
	}
	f := newFinding("ondelete-strategy", SeverityHigh, sts,
		"updateStrategy.type is OnDelete: applying a change leaves every pod on the old spec until a human deletes it",
		"use updateStrategy.type: RollingUpdate unless a human-gated rollout is a deliberate requirement")
	return &f
}

func checkNoPDB(sts StatefulSet, inv *Inventory) *Finding {
	labels := sts.podLabels()
	ns := namespaceOf(sts.Metadata)

	if len(labels) == 0 {
		f := newFinding("no-pdb", SeverityHigh, sts,
			"pod template carries no labels, so no PodDisruptionBudget can select these pods",
			"label the pod template and add a PodDisruptionBudget that selects it")
		return &f
	}

	for _, pdb := range inv.PDBs {
		if namespaceOf(pdb.Metadata) != ns {
			continue
		}
		if pdb.Spec.Selector.matches(labels) {
			return nil
		}
	}

	f := newFinding("no-pdb", SeverityHigh, sts,
		fmt.Sprintf("no PodDisruptionBudget in namespace %q selects labels %s", ns, formatLabels(labels)),
		"add a PodDisruptionBudget with maxUnavailable: 1 selecting these pods, so a node drain cannot take the quorum")
	return &f
}

func checkSingleReplica(sts StatefulSet, _ *Inventory) *Finding {
	if sts.replicas() != 1 {
		return nil
	}
	detail := "spec.replicas is 1"
	if sts.Spec.Replicas == nil {
		detail = "spec.replicas is unset, which means 1"
	}
	f := newFinding("single-replica", SeverityHigh, sts,
		detail+": the workload goes down for the whole duration of any node drain or rollout",
		"run at least 3 replicas for a quorum-based system, or accept the downtime explicitly and silence this check with --only")
	return &f
}

func checkReadinessProbe(sts StatefulSet, _ *Inventory) *Finding {
	var missing []string
	for _, c := range sts.Spec.Template.Spec.Containers {
		if c.ReadinessProbe == nil {
			missing = append(missing, containerName(c))
		}
	}
	if len(missing) == 0 {
		return nil
	}
	f := newFinding("missing-readiness-probe", SeverityMedium, sts,
		fmt.Sprintf("container(s) %s have no readinessProbe, so the ordered rollout advances to the next ordinal before the previous pod can serve", joinNames(missing)),
		"add a readinessProbe that actually checks the data path, not just a TCP port")
	return &f
}

func checkParallelPodManagement(sts StatefulSet, _ *Inventory) *Finding {
	if sts.Spec.PodManagementPolicy != "Parallel" {
		return nil
	}
	f := newFinding("parallel-pod-management", SeverityMedium, sts,
		"podManagementPolicy is Parallel: pods are created and deleted all at once, which drops the ordering guarantee that is the reason to use a StatefulSet",
		"use OrderedReady unless the workload genuinely has no bootstrap order")
	return &f
}

func checkNoVolumeClaimTemplates(sts StatefulSet, _ *Inventory) *Finding {
	if len(sts.Spec.VolumeClaimTemplates) > 0 {
		return nil
	}
	for _, v := range sts.Spec.Template.Spec.Volumes {
		if present(v.PersistentVolumeClaim) {
			return nil
		}
	}
	f := newFinding("no-volume-claim-templates", SeverityMedium, sts,
		"no volumeClaimTemplates and no persistentVolumeClaim volume: the stable storage guarantee is unused",
		"add volumeClaimTemplates, or switch to a Deployment if the workload is really stateless")
	return &f
}

func checkPartition(sts StatefulSet, _ *Inventory) *Finding {
	ru := sts.Spec.UpdateStrategy.RollingUpdate
	if ru == nil || ru.Partition == nil || *ru.Partition <= 0 {
		return nil
	}
	p := *ru.Partition
	f := newFinding("partition-left-set", SeverityMedium, sts,
		fmt.Sprintf("rollingUpdate.partition is %d: ordinals 0-%d stay on the old spec forever, which is a canary nobody finished", p, p-1),
		"set partition to 0 (or remove it) to let the rollout reach every ordinal")
	return &f
}

func checkResourceRequests(sts StatefulSet, _ *Inventory) *Finding {
	var missing []string
	for _, c := range sts.Spec.Template.Spec.Containers {
		if c.Resources.Requests.empty() {
			missing = append(missing, containerName(c))
		}
	}
	if len(missing) == 0 {
		return nil
	}
	f := newFinding("missing-resource-requests", SeverityLow, sts,
		fmt.Sprintf("container(s) %s declare no resource requests, so the pod lands in BestEffort and is evicted first under pressure", joinNames(missing)),
		"set requests for cpu and memory on every container")
	return &f
}

func checkTerminationGrace(sts StatefulSet, _ *Inventory) *Finding {
	if sts.Spec.Template.Spec.TerminationGracePeriodSeconds != nil {
		return nil
	}
	f := newFinding("default-termination-grace", SeverityLow, sts,
		"terminationGracePeriodSeconds is unset, so the process gets the 30 second default to flush and close its WAL",
		"set terminationGracePeriodSeconds to something the storage engine can actually finish a clean shutdown in")
	return &f
}

func containerName(c container) string {
	if c.Name == "" {
		return "<unnamed>"
	}
	return c.Name
}

func joinNames(names []string) string {
	out := ""
	for i, n := range names {
		if i > 0 {
			out += ", "
		}
		out += n
	}
	return out
}

func formatLabels(labels map[string]string) string {
	keys := make([]string, 0, len(labels))
	for k := range labels {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	out := ""
	for i, k := range keys {
		if i > 0 {
			out += ","
		}
		out += k + "=" + labels[k]
	}
	return out
}
