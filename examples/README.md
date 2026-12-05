# examples

Two manifests that are wrong in the ways real manifests are wrong.

- `manifests/kafka.yaml` - three replicas, but `serviceName` points at a normal ClusterIP
  Service, `podManagementPolicy` is `Parallel`, a `partition: 2` canary was never finished,
  and there is no PodDisruptionBudget.
- `manifests/redis.yaml` - one replica, `OnDelete` update strategy, and `emptyDir` instead
  of a volume claim template, which means it is a Deployment wearing a StatefulSet costume.

Run the audit over them:

```sh
k8s-statefulset-audit --from-files examples/manifests
```

Expect exit 1: both files carry high-severity findings. CI asserts exactly that, so these
files double as an end-to-end test.
