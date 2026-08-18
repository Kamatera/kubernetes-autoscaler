/*
Copyright 2016 The Kubernetes Authors.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package kamatera

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	apiv1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/kubernetes/fake"
	k8stesting "k8s.io/client-go/testing"
	"sigs.k8s.io/cluster-autoscaler/pkg/cloudprovider"
)

const managerNodeAdoptionTestConfig = `
[global]
kamatera-api-client-id=1a222bbb3ccc44d5555e6ff77g88hh9i
kamatera-api-secret=9ii88h7g6f55555ee4444444dd33eee2
cluster-name=aaabbb
default-datacenter=IL
default-image=ubuntu
default-cpu=1a
default-ram=1024
default-disk=size=10
default-network=name=wan,ip=auto
default-script-base64=ZGVmYXVsdAo=

[nodegroup "ng1"]
min-size=0
max-size=2
`

func TestManager_newManager(t *testing.T) {
	cfg := strings.NewReader(`
[globalxxx]
`)
	_, err := newManager(cfg, nil)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "can't store data at section \"globalxxx\"")

	cfg = strings.NewReader(`
[global]
kamatera-api-client-id=1a222bbb3ccc44d5555e6ff77g88hh9i
kamatera-api-secret=9ii88h7g6f55555ee4444444dd33eee2
cluster-name=aaabbb
`)
	_, err = newManager(cfg, nil)
	assert.NoError(t, err)
}

func TestManager_refresh(t *testing.T) {
	cfg := strings.NewReader(fmt.Sprintf(`
[global]
kamatera-api-client-id=1a222bbb3ccc44d5555e6ff77g88hh9i
kamatera-api-secret=9ii88h7g6f55555ee4444444dd33eee2
cluster-name=aaabbb
filter-name-prefix=myprefix
default-datacenter=IL
default-image=ubuntu
default-cpu=1a
default-ram=1024
default-disk=size=10
default-network=name=wan,ip=auto
default-script-base64=ZGVmYXVsdAo=

[nodegroup "ng1"]
min-size=1
max-size=2

[nodegroup "ng2"]
min-size=4
max-size=5
`))
	kubeClient := fake.NewClientset()
	m, err := newManager(cfg, kubeClient)
	assert.NoError(t, err)

	client := kamateraClientMock{}
	m.client = &client
	ctx := context.Background()

	serverName1 := "myprefix" + mockKamateraServerName()
	serverName2 := "myprefix" + mockKamateraServerName()
	serverName3 := "myprefix" + mockKamateraServerName()
	serverName4 := "myprefix" + mockKamateraServerName()
	client.On(
		"ListServers", ctx, m.instances, "myprefix", defaultKamateraProviderIDPrefix,
	).Return(
		[]Server{
			{
				Name: "myprefix" + mockKamateraServerName(),
				Tags: []string{
					fmt.Sprintf("%s%s", clusterServerTagPrefix, "aaabbb"),
					fmt.Sprintf("%s%s", nodeGroupTagPrefix, "ng1"),
				},
			},
			{
				Name: serverName1,
				Tags: []string{
					fmt.Sprintf("%s%s", clusterServerTagPrefix, "aaabbb"),
					fmt.Sprintf("%s%s", nodeGroupTagPrefix, "ng1"),
				},
				PowerOn: true,
			},
			{
				Name: serverName2, Tags: []string{
					fmt.Sprintf("%s%s", nodeGroupTagPrefix, "ng1"),
					fmt.Sprintf("%s%s", clusterServerTagPrefix, "aaabbb"),
				},
				PowerOn: true,
			},
			{
				Name: serverName3, Tags: []string{
					fmt.Sprintf("%s%s", nodeGroupTagPrefix, "ng1"),
					fmt.Sprintf("%s%s", clusterServerTagPrefix, "aaabbb"),
				},
				PowerOn: true,
			},
			{
				Name: serverName4, Tags: []string{
					fmt.Sprintf("%s%s", nodeGroupTagPrefix, "ng2"),
					fmt.Sprintf("%s%s", clusterServerTagPrefix, "aaabbb"),
				},
				PowerOn: true,
			},
			{
				Name: "myprefix" + mockKamateraServerName(), Tags: []string{
					fmt.Sprintf("%s%s", nodeGroupTagPrefix, "ng2"),
					fmt.Sprintf("%s%s", clusterServerTagPrefix, "aaabbb"),
				},
				PowerOn: false,
			},
		},
		nil,
	).Once()
	assert.NoError(t, kubeClient.Tracker().Add(&apiv1.Node{
		ObjectMeta: metav1.ObjectMeta{Name: serverName1},
		Spec:       apiv1.NodeSpec{ProviderID: formatKamateraProviderID(m.config.providerIDPrefix, serverName1)},
	}))
	assert.NoError(t, kubeClient.Tracker().Add(&apiv1.Node{
		ObjectMeta: metav1.ObjectMeta{Name: serverName2},
		Spec:       apiv1.NodeSpec{ProviderID: formatKamateraProviderID(m.config.providerIDPrefix, serverName2)},
	}))
	assert.NoError(t, kubeClient.Tracker().Add(&apiv1.Node{
		ObjectMeta: metav1.ObjectMeta{Name: serverName3},
		Spec:       apiv1.NodeSpec{ProviderID: formatKamateraProviderID(m.config.providerIDPrefix, serverName3)},
	}))

	assert.NoError(t, kubeClient.Tracker().Add(&apiv1.Node{
		ObjectMeta: metav1.ObjectMeta{Name: serverName4},
		Spec:       apiv1.NodeSpec{ProviderID: formatKamateraProviderID(m.config.providerIDPrefix, serverName4)},
	}))
	err = m.refresh()
	assert.NoError(t, err)
	assert.Equal(t, 2, len(m.nodeGroups))
	assert.Equal(t, 4, len(m.nodeGroups["ng1"].instances))
	targetSize, _ := m.nodeGroups["ng1"].TargetSize(context.Background())
	assert.Equal(t, 3, targetSize)
	assert.Equal(t, 2, len(m.nodeGroups["ng2"].instances))
	for _, serverName := range []string{serverName4} {
		_, _ = m.nodeGroups["ng2"].findInstanceForNode(&apiv1.Node{
			ObjectMeta: metav1.ObjectMeta{
				Name: serverName,
			},
			Spec: apiv1.NodeSpec{
				ProviderID: formatKamateraProviderID(m.config.providerIDPrefix, serverName),
			},
		})
	}
	targetSize, _ = m.nodeGroups["ng2"].TargetSize(context.Background())
	assert.Equal(t, 1, targetSize)

	// test api error
	client.On(
		"ListServers", ctx, m.instances, "myprefix", defaultKamateraProviderIDPrefix,
	).Return(
		[]Server{},
		fmt.Errorf("error on API call"),
	).Once()
	err = m.refresh()
	assert.Error(t, err)
	assert.Equal(t, "failed to get list of Kamatera servers from Kamatera API: error on API call", err.Error())
}

func TestManager_refresh_ExternallyPoweredOnWaitsForKubernetesNode(t *testing.T) {
	cfg := strings.NewReader(managerNodeAdoptionTestConfig)
	kubeClient := fake.NewSimpleClientset()
	m, err := newManager(cfg, kubeClient)
	assert.NoError(t, err)

	client := kamateraClientMock{}
	m.client = &client
	ctx := context.Background()
	serverName := mockKamateraServerName()
	providerID := formatKamateraProviderID(m.config.providerIDPrefix, serverName)
	tags := []string{
		fmt.Sprintf("%s%s", clusterServerTagPrefix, "aaabbb"),
		fmt.Sprintf("%s%s", nodeGroupTagPrefix, "ng1"),
	}

	client.On("ListServers", ctx, m.instances, "", defaultKamateraProviderIDPrefix).Return(
		[]Server{{Name: serverName, Tags: tags, PowerOn: false}}, nil,
	).Once()
	assert.NoError(t, m.refresh())
	assert.Nil(t, m.instances[providerID].Status)

	client.On("ListServers", ctx, m.instances, "", defaultKamateraProviderIDPrefix).Return(
		[]Server{{Name: serverName, Tags: tags, PowerOn: true}}, nil,
	).Once()
	assert.NoError(t, m.refresh())
	assert.True(t, m.instances[providerID].PowerOn)
	assert.Nil(t, m.instances[providerID].Status)
	targetSize, err := m.nodeGroups["ng1"].TargetSize(context.Background())
	assert.NoError(t, err)
	assert.Equal(t, 0, targetSize)
	instances, err := m.nodeGroups["ng1"].Nodes(context.Background())
	assert.NoError(t, err)
	assert.Empty(t, instances)
	assert.True(t, m.instances[providerID].requiresNodeBeforeAdoption)

	client.On("ListServers", ctx, m.instances, "", defaultKamateraProviderIDPrefix).Return(
		[]Server{{Name: serverName, Tags: tags, PowerOn: false}}, nil,
	).Once()
	assert.NoError(t, m.refresh())
	assert.False(t, m.instances[providerID].PowerOn)
	assert.Nil(t, m.instances[providerID].Status)
	assert.True(t, m.instances[providerID].requiresNodeBeforeAdoption)

	client.On("ListServers", ctx, m.instances, "", defaultKamateraProviderIDPrefix).Return(
		[]Server{{Name: serverName, Tags: tags, PowerOn: true}}, nil,
	).Once()
	assert.NoError(t, m.refresh())
	assert.Nil(t, m.instances[providerID].Status)

	assert.NoError(t, kubeClient.Tracker().Add(&apiv1.Node{
		ObjectMeta: metav1.ObjectMeta{Name: serverName},
		Spec:       apiv1.NodeSpec{ProviderID: providerID},
	}))
	client.On("ListServers", ctx, m.instances, "", defaultKamateraProviderIDPrefix).Return(
		[]Server{{Name: serverName, Tags: tags, PowerOn: true}}, nil,
	).Once()
	assert.NoError(t, m.refresh())
	if assert.NotNil(t, m.instances[providerID].Status) {
		assert.Equal(t, cloudprovider.InstanceRunning, m.instances[providerID].Status.State)
	}
	assert.False(t, m.instances[providerID].requiresNodeBeforeAdoption)
	targetSize, err = m.nodeGroups["ng1"].TargetSize(context.Background())
	assert.NoError(t, err)
	assert.Equal(t, 1, targetSize)
}

func TestManager_refresh_ExternalPowerOnNodeListErrorPreservesState(t *testing.T) {
	kubeClient := fake.NewSimpleClientset()
	m, err := newManager(strings.NewReader(managerNodeAdoptionTestConfig), kubeClient)
	assert.NoError(t, err)

	client := kamateraClientMock{}
	m.client = &client
	ctx := context.Background()
	serverName := mockKamateraServerName()
	providerID := formatKamateraProviderID(m.config.providerIDPrefix, serverName)
	tags := []string{
		fmt.Sprintf("%s%s", clusterServerTagPrefix, "aaabbb"),
		fmt.Sprintf("%s%s", nodeGroupTagPrefix, "ng1"),
	}

	client.On("ListServers", ctx, m.instances, "", defaultKamateraProviderIDPrefix).Return(
		[]Server{{Name: serverName, Tags: tags, PowerOn: false}}, nil,
	).Once()
	assert.NoError(t, m.refresh())
	instance := m.instances[providerID]
	assert.False(t, instance.PowerOn)
	assert.True(t, instance.requiresNodeBeforeAdoption)

	kubeClient.PrependReactor("list", "nodes", func(k8stesting.Action) (bool, runtime.Object, error) {
		return true, nil, fmt.Errorf("node list unavailable")
	})
	client.On("ListServers", ctx, m.instances, "", defaultKamateraProviderIDPrefix).Return(
		[]Server{{Name: serverName, Tags: tags, PowerOn: true}}, nil,
	).Once()

	err = m.refresh()

	assert.EqualError(t, err, "failed to list Kubernetes nodes while checking externally powered-on Kamatera servers: node list unavailable")
	assert.False(t, instance.PowerOn)
	assert.Nil(t, instance.Status)
	assert.True(t, instance.requiresNodeBeforeAdoption)
}

func TestManager_refresh_FreshPoweredOnInstancePreservesStartupBehavior(t *testing.T) {
	kubeClient := fake.NewSimpleClientset()
	m, err := newManager(strings.NewReader(managerNodeAdoptionTestConfig), kubeClient)
	assert.NoError(t, err)

	client := kamateraClientMock{}
	m.client = &client
	serverName := mockKamateraServerName()
	providerID := formatKamateraProviderID(m.config.providerIDPrefix, serverName)
	tags := []string{
		fmt.Sprintf("%s%s", clusterServerTagPrefix, "aaabbb"),
		fmt.Sprintf("%s%s", nodeGroupTagPrefix, "ng1"),
	}
	client.On("ListServers", context.Background(), m.instances, "", defaultKamateraProviderIDPrefix).Return(
		[]Server{{Name: serverName, Tags: tags, PowerOn: true}}, nil,
	).Once()

	assert.NoError(t, m.refresh())
	instance := m.instances[providerID]
	if assert.NotNil(t, instance.Status) {
		assert.Equal(t, cloudprovider.InstanceRunning, instance.Status.State)
	}
	assert.False(t, instance.requiresNodeBeforeAdoption)
	targetSize, err := m.nodeGroups["ng1"].TargetSize(context.Background())
	assert.NoError(t, err)
	assert.Equal(t, 1, targetSize)
}

func TestKubernetesNodeInstanceIDs(t *testing.T) {
	providerIDPrefix := "rke2://"
	deletionTimestamp := metav1.Now()
	nodes := []apiv1.Node{
		{ObjectMeta: metav1.ObjectMeta{Name: "configured"}, Spec: apiv1.NodeSpec{ProviderID: "rke2://configured"}},
		{ObjectMeta: metav1.ObjectMeta{Name: "legacy-default"}, Spec: apiv1.NodeSpec{ProviderID: "kamatera://legacy-default"}},
		{ObjectMeta: metav1.ObjectMeta{Name: "legacy-bare"}, Spec: apiv1.NodeSpec{ProviderID: "legacy-bare"}},
		{ObjectMeta: metav1.ObjectMeta{Name: "empty-provider-id"}},
		{ObjectMeta: metav1.ObjectMeta{Name: "not-ready"}, Spec: apiv1.NodeSpec{ProviderID: "rke2://not-ready"}},
		{ObjectMeta: metav1.ObjectMeta{Name: "conflicting"}, Spec: apiv1.NodeSpec{ProviderID: "other://conflicting"}},
		{
			ObjectMeta: metav1.ObjectMeta{Name: "deleting", DeletionTimestamp: &deletionTimestamp},
			Spec:       apiv1.NodeSpec{ProviderID: "rke2://deleting"},
		},
	}

	instanceIDs := kubernetesNodeInstanceIDs(nodes, providerIDPrefix)
	actual := make([]string, 0, len(instanceIDs))
	for instanceID := range instanceIDs {
		actual = append(actual, instanceID)
	}

	assert.ElementsMatch(t, []string{
		"rke2://configured",
		"rke2://legacy-default",
		"rke2://legacy-bare",
		"rke2://empty-provider-id",
		"rke2://not-ready",
	}, actual)
}

func TestManager_refreshInvalidServerConfiguration(t *testing.T) {
	cfgString := ""
	assertRefreshServerConfigError(t, cfgString, "script for node group ng1 is empty")
	cfgString = "default-script-base64=invalid"
	assertRefreshServerConfigError(t, cfgString, "failed to decode script for node group ng1: illegal base64 data")
	cfgString = "default-script-base64=ZGVmYXVsdAo="
	assertRefreshServerConfigError(t, cfgString, "datacenter for node group ng1 is empty")
	cfgString += "\ndefault-datacenter=IL"
	assertRefreshServerConfigError(t, cfgString, "image for node group ng1 is empty")
	cfgString += "\ndefault-image=ubuntu"
	assertRefreshServerConfigError(t, cfgString, "cpu for node group ng1 is empty")
	cfgString += "\ndefault-cpu=1a"
	assertRefreshServerConfigError(t, cfgString, "ram for node group ng1 is empty")
	cfgString += "\ndefault-ram=1024"
	assertRefreshServerConfigError(t, cfgString, "no disks for node group ng1")
	cfgString += "\ndefault-disk=size=10"
	assertRefreshServerConfigError(t, cfgString, "no networks for node group ng1")
	cfgString += "\ndefault-network=name=wan,ip=auto"
	assertRefreshServerConfigError(t, cfgString, "")
}

func assertRefreshServerConfigError(t *testing.T, cfgString string, expectedError string) {
	cfg := strings.NewReader(fmt.Sprintf(`
[global]
kamatera-api-client-id=1a222bbb3ccc44d5555e6ff77g88hh9i
kamatera-api-secret=9ii88h7g6f55555ee4444444dd33eee2
cluster-name=aaabbb
%s

[nodegroup "ng1"]
`, cfgString))
	m, err := newManager(cfg, nil)
	assert.NoError(t, err)
	client := kamateraClientMock{}
	m.client = &client
	ctx := context.Background()
	serverName1 := mockKamateraServerName()
	client.On(
		"ListServers", ctx, m.instances, "", defaultKamateraProviderIDPrefix,
	).Return(
		[]Server{
			{Name: serverName1, Tags: []string{fmt.Sprintf("%s%s", clusterServerTagPrefix, "aaabbb"), fmt.Sprintf("%s%s", nodeGroupTagPrefix, "ng1")}},
		},
		nil,
	).Once()
	err = m.refresh()
	if expectedError == "" {
		assert.NoError(t, err)
	} else {
		assert.Error(t, err)
		assert.Contains(t, err.Error(), expectedError)
	}
}

func TestManager_addCreatingInstance(t *testing.T) {
	cfg := strings.NewReader(`
[global]
kamatera-api-client-id=1a222bbb3ccc44d5555e6ff77g88hh9i
kamatera-api-secret=9ii88h7g6f55555ee4444444dd33eee2
provider-id-prefix=rke2://
cluster-name=aaabbb
`)
	m, err := newManager(cfg, nil)
	assert.NoError(t, err)

	serverName := mockKamateraServerName()
	commandID := "mock-command-id"
	tags := []string{"tag1", "tag2"}

	instance := m.addCreatingInstance(serverName, commandID, tags)
	assert.NotNil(t, instance)
	assert.Equal(t, formatKamateraProviderID("rke2://", serverName), instance.Id)
	assert.Equal(t, cloudprovider.InstanceCreating, instance.Status.State)
	assert.Equal(t, commandID, instance.StatusCommandId)
	assert.Equal(t, InstanceCommandCreating, instance.StatusCommandCode)
	assert.Equal(t, tags, instance.Tags)

	// Verify instance was added to manager's instances map.
	assert.Same(t, instance, m.instances[instance.Id])
}

func TestManager_addCreatingInstanceWithEmptyCommandIDSetsCreateError(t *testing.T) {
	cfg := strings.NewReader(`
[global]
kamatera-api-client-id=1a222bbb3ccc44d5555e6ff77g88hh9i
kamatera-api-secret=9ii88h7g6f55555ee4444444dd33eee2
provider-id-prefix=rke2://
cluster-name=aaabbb
`)
	m, err := newManager(cfg, nil)
	assert.NoError(t, err)

	serverName := mockKamateraServerName()
	instance := m.addCreatingInstance(serverName, "", []string{"tag1"})

	assert.NotNil(t, instance)
	assert.Equal(t, cloudprovider.InstanceCreating, instance.Status.State)
	if assert.NotNil(t, instance.Status.ErrorInfo) {
		assert.Equal(t, cloudprovider.OtherErrorClass, instance.Status.ErrorInfo.ErrorClass)
		assert.Equal(t, string(InstanceErrorDidNotStart), instance.Status.ErrorInfo.ErrorCode)
	}
	assert.Equal(t, "", instance.StatusCommandId)
	assert.Equal(t, InstanceCommandNone, instance.StatusCommandCode)
}

func TestManager_snapshotInstances(t *testing.T) {
	cfg := strings.NewReader(`
[global]
kamatera-api-client-id=1a222bbb3ccc44d5555e6ff77g88hh9i
kamatera-api-secret=9ii88h7g6f55555ee4444444dd33eee2
cluster-name=aaabbb
`)
	m, err := newManager(cfg, nil)
	assert.NoError(t, err)

	serverName1 := mockKamateraServerName()
	serverName2 := mockKamateraServerName()
	m.instances[serverName1] = &Instance{Id: serverName1, PowerOn: true}
	m.instances[serverName2] = &Instance{Id: serverName2, PowerOn: false}

	// Get snapshot
	snapshot := m.snapshotInstances()

	// Verify snapshot has same content
	assert.Equal(t, 2, len(snapshot))
	assert.Equal(t, serverName1, snapshot[serverName1].Id)
	assert.Equal(t, serverName2, snapshot[serverName2].Id)

	// Verify snapshot is independent copy (modifying snapshot doesn't affect original)
	delete(snapshot, serverName1)
	assert.Equal(t, 1, len(snapshot))
	assert.Equal(t, 2, len(m.instances))

	// Verify original still has both instances
	assert.NotNil(t, m.instances[serverName1])
	assert.NotNil(t, m.instances[serverName2])
}

func TestManager_addCreatingInstanceConcurrent(t *testing.T) {
	cfg := strings.NewReader(`
[global]
kamatera-api-client-id=1a222bbb3ccc44d5555e6ff77g88hh9i
kamatera-api-secret=9ii88h7g6f55555ee4444444dd33eee2
cluster-name=aaabbb
`)
	m, err := newManager(cfg, nil)
	assert.NoError(t, err)

	const numGoroutines = 50
	done := make(chan bool, numGoroutines)

	// Concurrently add instances
	for i := 0; i < numGoroutines; i++ {
		go func(idx int) {
			serverName := fmt.Sprintf("server-%d", idx)
			instance := m.addCreatingInstance(serverName, fmt.Sprintf("cmd-%d", idx), []string{"tag1"})
			assert.NotNil(t, instance)
			done <- true
		}(i)
	}

	// Wait for all goroutines to complete
	for i := 0; i < numGoroutines; i++ {
		<-done
	}

	// Verify all instances were added
	assert.Equal(t, numGoroutines, len(m.instances))
}

func TestManager_snapshotInstancesConcurrent(t *testing.T) {
	cfg := strings.NewReader(`
[global]
kamatera-api-client-id=1a222bbb3ccc44d5555e6ff77g88hh9i
kamatera-api-secret=9ii88h7g6f55555ee4444444dd33eee2
cluster-name=aaabbb
`)
	m, err := newManager(cfg, nil)
	assert.NoError(t, err)

	// Pre-populate some instances
	for i := 0; i < 10; i++ {
		serverName := fmt.Sprintf("server-%d", i)
		m.instances[serverName] = &Instance{Id: serverName, PowerOn: true}
	}

	const numGoroutines = 50
	done := make(chan bool, numGoroutines*2)

	// Concurrently snapshot and add instances
	for i := 0; i < numGoroutines; i++ {
		// Snapshot goroutine
		go func() {
			snapshot := m.snapshotInstances()
			assert.NotNil(t, snapshot)
			done <- true
		}()
		// Add instance goroutine
		go func(idx int) {
			serverName := fmt.Sprintf("new-server-%d", idx)
			instance := m.addCreatingInstance(serverName, fmt.Sprintf("cmd-%d", idx), []string{"tag1"})
			assert.NotNil(t, instance)
			done <- true
		}(i)
	}

	// Wait for all goroutines to complete
	for i := 0; i < numGoroutines*2; i++ {
		<-done
	}
}

func TestManager_getNodeGroupInstances_HandleScaleDownRespectsMaxPoweredOffServers(t *testing.T) {
	tests := []struct {
		name                          string
		maxPoweredOffServers          int
		existingPoweredOffCount       int
		existingTerminatingPoweredOff bool
		expectTerminate               bool
	}{
		{
			name:                    "first powered off server is kept",
			maxPoweredOffServers:    1,
			existingPoweredOffCount: 0,
			expectTerminate:         false,
		},
		{
			name:                    "cap reached triggers terminate",
			maxPoweredOffServers:    1,
			existingPoweredOffCount: 1,
			expectTerminate:         true,
		},
		{
			name:                          "terminating powered off server does not count towards cap",
			maxPoweredOffServers:          1,
			existingTerminatingPoweredOff: true,
			expectTerminate:               false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			client := kamateraClientMock{}
			ctx := context.Background()
			providerIDPrefix := "rke2://"
			clusterTag := fmt.Sprintf("%s%s", clusterServerTagPrefix, "aaabbb")
			nodeGroupTag := fmt.Sprintf("%s%s", nodeGroupTagPrefix, "ng1")
			targetName := mockKamateraServerName()
			targetProviderID := formatKamateraProviderID(providerIDPrefix, targetName)
			targetInstance := &Instance{
				Id:                targetProviderID,
				PowerOn:           false,
				Tags:              []string{clusterTag, nodeGroupTag},
				Status:            &cloudprovider.InstanceStatus{State: cloudprovider.InstanceDeleting},
				StatusCommandId:   "cmd-poweroff",
				StatusCommandCode: InstanceCommandPoweroff,
			}

			nodeGroupInstances := map[string]*Instance{targetProviderID: targetInstance}
			managerInstances := map[string]*Instance{targetProviderID: targetInstance}
			servers := []Server{{Name: targetName, PowerOn: false, Tags: []string{clusterTag, nodeGroupTag}}}

			for i := 0; i < tt.existingPoweredOffCount; i++ {
				existingName := mockKamateraServerName()
				existingProviderID := formatKamateraProviderID(providerIDPrefix, existingName)
				existingInstance := &Instance{
					Id:      existingProviderID,
					PowerOn: false,
					Tags:    []string{clusterTag, nodeGroupTag},
				}
				nodeGroupInstances[existingProviderID] = existingInstance
				managerInstances[existingProviderID] = existingInstance
				servers = append(servers, Server{Name: existingName, PowerOn: false, Tags: []string{clusterTag, nodeGroupTag}})
			}

			if tt.existingTerminatingPoweredOff {
				existingName := mockKamateraServerName()
				existingProviderID := formatKamateraProviderID(providerIDPrefix, existingName)
				existingInstance := &Instance{
					Id:                existingProviderID,
					PowerOn:           false,
					Tags:              []string{clusterTag, nodeGroupTag},
					Status:            &cloudprovider.InstanceStatus{State: cloudprovider.InstanceDeleting},
					StatusCommandId:   "cmd-terminate",
					StatusCommandCode: InstanceCommandTerminate,
				}
				nodeGroupInstances[existingProviderID] = existingInstance
				managerInstances[existingProviderID] = existingInstance
				servers = append(servers, Server{Name: existingName, PowerOn: false, Tags: []string{clusterTag, nodeGroupTag}})
				client.On("getCommandStatus", ctx, "cmd-terminate").Return(CommandStatusPending, nil).Once()
			}

			m := &manager{
				client: &client,
				config: &kamateraConfig{
					clusterName:      "aaabbb",
					providerIDPrefix: providerIDPrefix,
				},
				nodeGroups: map[string]*NodeGroup{
					"ng1": {id: "ng1", instances: nodeGroupInstances},
				},
				instances: managerInstances,
			}

			client.On("getCommandStatus", ctx, "cmd-poweroff").Return(CommandStatusComplete, nil).Once()
			if tt.expectTerminate {
				client.On("StartServerTerminate", ctx, targetName, true).Return("cmd-terminate", nil).Once()
			}

			instances, err := m.getNodeGroupInstances("ng1", servers, &nodeGroupConfig{
				PoweroffOnScaleDown:           true,
				PoweroffOnScaleDownMaxServers: tt.maxPoweredOffServers,
			}, nil)
			assert.NoError(t, err)
			instance, exists := instances[targetProviderID]
			assert.True(t, exists)
			assert.Same(t, targetInstance, instance)

			if tt.expectTerminate {
				assert.NotNil(t, instance.Status)
				assert.Equal(t, cloudprovider.InstanceDeleting, instance.Status.State)
				assert.Equal(t, "cmd-terminate", instance.StatusCommandId)
				assert.Equal(t, InstanceCommandTerminate, instance.StatusCommandCode)
			} else {
				assert.Nil(t, instance.Status)
				assert.Equal(t, "", instance.StatusCommandId)
				assert.Equal(t, InstanceCommandNone, instance.StatusCommandCode)
			}
		})
	}
}

func TestManager_getNodeGroupInstances_RemovesStaleCreatingInstanceMissingFromAPI(t *testing.T) {
	providerIDPrefix := "rke2://"
	clusterTag := fmt.Sprintf("%s%s", clusterServerTagPrefix, "aaabbb")
	nodeGroupTag := fmt.Sprintf("%s%s", nodeGroupTagPrefix, "ng1")
	staleName := mockKamateraServerName()
	staleProviderID := formatKamateraProviderID(providerIDPrefix, staleName)
	staleInstance := &Instance{
		Id:      staleProviderID,
		PowerOn: false,
		Tags:    []string{clusterTag, nodeGroupTag},
		Status:  &cloudprovider.InstanceStatus{State: cloudprovider.InstanceCreating},
	}

	m := &manager{
		client: &kamateraClientMock{},
		config: &kamateraConfig{
			clusterName:      "aaabbb",
			providerIDPrefix: providerIDPrefix,
		},
		nodeGroups: map[string]*NodeGroup{
			"ng1": {id: "ng1", instances: map[string]*Instance{staleProviderID: staleInstance}},
		},
		instances: map[string]*Instance{staleProviderID: staleInstance},
	}

	instances, err := m.getNodeGroupInstances("ng1", nil, &nodeGroupConfig{}, nil)
	assert.NoError(t, err)
	assert.NotContains(t, instances, staleProviderID)
	assert.NotContains(t, m.instances, staleProviderID)
}
