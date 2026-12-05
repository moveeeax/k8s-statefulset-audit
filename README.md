# k8s-statefulset-audit
Audits StatefulSet manifests offline and reports the configuration mistakes that only hurt during a rolling update or a node loss: no headless service, no PDB, OnDelete update strategy, missing probes and single-replica stateful workloads.
