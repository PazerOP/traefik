package docker

import (
	"context"
	"errors"
	"os"
	"regexp"
	"strings"

	"github.com/docker/docker/client"
	"github.com/rs/zerolog/log"
)

var (
	// cgroup v1: "N:name:/docker/<64-hex-id>"
	cgroupV1Re = regexp.MustCompile(`\d+:[^:]*:/docker/([a-f0-9]{64})`)
	// cgroup v2: "0::/system.slice/docker-<64-hex-id>.scope"
	cgroupV2Re = regexp.MustCompile(`docker-([a-f0-9]{64})\.scope`)
)

// detectSelfContainerID reads /proc/self/cgroup to find the current container's ID.
// Returns an error if not running inside a Docker container or the ID cannot be determined.
func detectSelfContainerID() (string, error) {
	data, err := os.ReadFile("/proc/self/cgroup")
	if err != nil {
		return "", err
	}

	for _, line := range strings.Split(string(data), "\n") {
		if m := cgroupV1Re.FindStringSubmatch(line); m != nil {
			return m[1], nil
		}
		if m := cgroupV2Re.FindStringSubmatch(line); m != nil {
			return m[1], nil
		}
	}

	return "", errors.New("container ID not found in /proc/self/cgroup")
}

// joinContainerNetworks connects Traefik (selfID) to every Docker network that
// an enabled, running container is attached to. Already-connected errors are silently ignored.
func joinContainerNetworks(ctx context.Context, apiClient client.NetworkAPIClient, selfID string, containers []dockerData) {
	logger := log.Ctx(ctx)

	for _, container := range containers {
		if !container.ExtraConf.Enable || container.Status != "running" {
			continue
		}

		for _, network := range container.NetworkSettings.Networks {
			err := apiClient.NetworkConnect(ctx, network.ID, selfID, nil)
			if err == nil {
				logger.Info().Msgf("AutoJoinNetworks: joined network %q for container %q", network.Name, container.Name)
				continue
			}
			// Docker returns a 403 or a message containing "already exists" when already connected.
			if strings.Contains(err.Error(), "already exists") || strings.Contains(err.Error(), "endpoint with name") {
				continue
			}
			logger.Warn().Err(err).Msgf("AutoJoinNetworks: failed to join network %q (%s) for container %q", network.Name, network.ID, container.Name)
		}
	}
}
