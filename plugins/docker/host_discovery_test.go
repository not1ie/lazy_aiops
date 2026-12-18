package docker

import "testing"

func TestParseHostRuntimeProbe(t *testing.T) {
	cases := []struct {
		name         string
		output       string
		wantMode     string
		wantRole     string
		wantRuntime  string
		wantK8sVer   string
		wantContCnt  int
	}{
		{
			name: "k8s master",
			output: `
DOCKER_INSTALLED=1
DOCKER_RUNNING=1
DOCKER_VER=24.0.7
DOCKER_CONTAINERS=18
DOCKER_IMAGES=12
SWARM_STATE=inactive
SWARM_CONTROL=false
CONTAINERD_ACTIVE=1
KUBELET_ACTIVE=1
K8S_MASTER=1
K8S_VER=v1.29.2
HAS_KUBECONFIG=1
`,
			wantMode:    "cluster",
			wantRole:    "k8s_master",
			wantRuntime: "docker",
			wantK8sVer:  "v1.29.2",
			wantContCnt: 18,
		},
		{
			name: "k8s worker with containerd",
			output: `
DOCKER_INSTALLED=0
DOCKER_RUNNING=0
DOCKER_VER=
DOCKER_CONTAINERS=0
DOCKER_IMAGES=0
SWARM_STATE=inactive
SWARM_CONTROL=false
CONTAINERD_ACTIVE=1
KUBELET_ACTIVE=1
K8S_MASTER=0
K8S_VER=v1.28.4
HAS_KUBECONFIG=0
`,
			wantMode:    "cluster",
			wantRole:    "k8s_worker",
			wantRuntime: "containerd",
			wantK8sVer:  "v1.28.4",
		},
		{
			name: "standalone docker",
			output: `
DOCKER_INSTALLED=1
DOCKER_RUNNING=1
DOCKER_VER=26.1.3
DOCKER_CONTAINERS=5
DOCKER_IMAGES=9
SWARM_STATE=inactive
SWARM_CONTROL=false
CONTAINERD_ACTIVE=1
KUBELET_ACTIVE=0
K8S_MASTER=0
K8S_VER=
HAS_KUBECONFIG=0
`,
			wantMode:    "standalone",
			wantRole:    "docker_standalone",
			wantRuntime: "docker",
			wantContCnt: 5,
		},
		{
			name: "swarm manager",
			output: `
DOCKER_INSTALLED=1
DOCKER_RUNNING=1
DOCKER_VER=25.0.1
DOCKER_CONTAINERS=4
DOCKER_IMAGES=6
SWARM_STATE=active
SWARM_CONTROL=true
CONTAINERD_ACTIVE=1
KUBELET_ACTIVE=0
K8S_MASTER=0
K8S_VER=
HAS_KUBECONFIG=0
`,
			wantMode:    "cluster",
			wantRole:    "swarm_manager",
			wantRuntime: "docker",
			wantContCnt: 4,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := parseHostRuntimeProbe(tc.output)
			if got.DeployMode != tc.wantMode || got.NodeRole != tc.wantRole || got.Runtime != tc.wantRuntime {
				t.Fatalf("got mode=%s role=%s runtime=%s; want %s/%s/%s", got.DeployMode, got.NodeRole, got.Runtime, tc.wantMode, tc.wantRole, tc.wantRuntime)
			}
			if got.K8sVersion != tc.wantK8sVer || got.ContainerCount != tc.wantContCnt {
				t.Fatalf("got k8s=%s containers=%d; want %s/%d", got.K8sVersion, got.ContainerCount, tc.wantK8sVer, tc.wantContCnt)
			}
		})
	}
}
