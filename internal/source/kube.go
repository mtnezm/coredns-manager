package source

import (
	"context"
	"fmt"
	"time"

	"github.com/mtnezm/coredns-manager/internal/config"
	"github.com/mtnezm/coredns-manager/internal/kube"
	"github.com/mtnezm/coredns-manager/internal/store"
)

// Kube manages a CoreDNS ConfigMap (keys = files). The kubelet syncs the mounted volume (up to ~1 min) and
// the reload plugin picks the change up; resourceVersion gives optimistic concurrency.
type Kube struct {
	cfg config.Source
	st  *store.Store
	c   *kube.Client
}

func newKube(c config.Source, st *store.Store) (*Kube, error) {
	cl, err := kube.Get(c.Kubernetes.APIServer)
	if err != nil {
		return nil, err
	}
	return &Kube{cfg: c, st: st, c: cl}, nil
}

func (k *Kube) Config() config.Source { return k.cfg }
func (k *Kube) Delivery() string      { return "configmap" }

func (k *Kube) Load(ctx context.Context) (*Snapshot, error) {
	cm, err := k.c.GetConfigMap(ctx, k.cfg.Kubernetes.Namespace, k.cfg.Kubernetes.ConfigMap)
	if err != nil {
		return nil, err
	}
	return &Snapshot{Rev: cm.Metadata.ResourceVersion, Files: toFiles(cm.Data)}, nil
}

func (k *Kube) Apply(ctx context.Context, base string, changes []Change, message string, a Author) (string, error) {
	cm, err := k.c.GetConfigMap(ctx, k.cfg.Kubernetes.Namespace, k.cfg.Kubernetes.ConfigMap)
	if err != nil {
		return "", err
	}
	if cm.Metadata.ResourceVersion != base {
		return "", ErrConflict
	}
	before := &Snapshot{Rev: cm.Metadata.ResourceVersion, Files: toFiles(cm.Data)}
	if cm.Data == nil {
		cm.Data = map[string]string{}
	}
	for _, c := range changes {
		cm.Data[c.Path] = c.Content
	}
	if cm.Metadata.Annotations == nil {
		cm.Metadata.Annotations = map[string]string{}
	}
	cm.Metadata.Annotations["coredns-manager/changed-by"] = a.Username
	cm.Metadata.Annotations["coredns-manager/changed-at"] = time.Now().UTC().Format(time.RFC3339)
	cm.Metadata.Annotations["coredns-manager/change"] = truncate(message, 200)
	out, err := k.c.UpdateConfigMap(ctx, cm)
	if kube.IsConflict(err) {
		return "", ErrConflict
	}
	if err != nil {
		return "", fmt.Errorf("update ConfigMap: %w", err)
	}
	snapshotHistory{k.cfg.ID, k.st}.record(ctx, before, out.Metadata.ResourceVersion, out.Data, message, a)
	return out.Metadata.ResourceVersion, nil
}

func (k *Kube) History(ctx context.Context, limit int) ([]Revision, error) {
	return snapshotHistory{k.cfg.ID, k.st}.History(ctx, limit)
}

func (k *Kube) At(ctx context.Context, rev string) (map[string]string, error) {
	return snapshotHistory{k.cfg.ID, k.st}.At(ctx, rev)
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}
