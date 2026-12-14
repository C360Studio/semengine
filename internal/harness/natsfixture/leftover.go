package natsfixture

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"

	"github.com/moby/moby/api/pkg/stdcopy"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/network"
	"github.com/moby/moby/client"
	"github.com/testcontainers/testcontainers-go"
)

// CollectLeftovers writes the evidence of every container carrying the fixture's label to
// <dir>/leftover/<label value>-<short id>/: server.log from Docker and, for a running container,
// jetstream.json read through its client port. A go test -timeout panic runs no cleanup, so the
// servers of the test process it killed are still running, and only a step after the process can
// read them (#962). It removes nothing. It returns an error only when Docker cannot list the
// containers; what goes wrong for one container is written to out and into its folder.
func CollectLeftovers(ctx context.Context, dir string, out io.Writer) error {
	return collectLeftovers(ctx, dir, testLabel, out)
}

// collectLeftovers is CollectLeftovers over the containers matching label (a key, or key=value).
func collectLeftovers(ctx context.Context, dir, label string, out io.Writer) error {
	// Ryuk off before this process's first testcontainers call, as prepareDocker does, but without
	// its sweep, which could remove the very containers this collects: testcontainers reads its
	// configuration once per process, so a collect that ran first would otherwise turn Ryuk on for
	// every fixture after it.
	if err := os.Setenv("TESTCONTAINERS_RYUK_DISABLED", "true"); err != nil {
		return fmt.Errorf("turning Ryuk off: %w", err)
	}
	cli, err := testcontainers.NewDockerClientWithOpts(ctx)
	if err != nil {
		return fmt.Errorf("docker client: %w", err)
	}
	defer func() { _ = cli.Close() }()
	list, err := cli.ContainerList(ctx, client.ContainerListOptions{All: true, Filters: make(client.Filters).Add("label", label)})
	if err != nil {
		return fmt.Errorf("list containers labelled %s: %w", label, err)
	}
	if len(list.Items) == 0 {
		fmt.Fprintf(out, "natsevidence: no container labelled %s\n", label)
		return nil
	}
	host, hostErr := daemonHost(ctx)
	for _, item := range list.Items {
		folder := filepath.Join(dir, "leftover", safeName(item.Labels[testLabel]+"-"+shortID(item.ID)))
		log, url, note := leftover(ctx, cli, item.ID, host, hostErr)
		if err := writeEvidence(folder, log, note, readJetStream(ctx, url)); err != nil {
			fmt.Fprintf(out, "natsevidence: container %s: write %s: %v\n", shortID(item.ID), folder, err)
			continue
		}
		fmt.Fprintf(out, "natsevidence: container %s (%s): evidence in %s\n", shortID(item.ID), item.State, folder)
	}
	return nil
}

// leftover reads one container's log, keeping its last maxLogBytes, and its client URL when it is
// running; note says what could not be read.
func leftover(ctx context.Context, cli *testcontainers.DockerClient, id, host string, hostErr error) (log []byte, url string, note error) {
	var notes []error
	var buf bytes.Buffer
	if rc, err := cli.ContainerLogs(ctx, id, client.ContainerLogsOptions{ShowStdout: true, ShowStderr: true}); err != nil {
		notes = append(notes, fmt.Errorf("container log: %w", err))
	} else {
		if _, err := stdcopy.StdCopy(&buf, &buf, rc); err != nil {
			notes = append(notes, fmt.Errorf("container log: %w", err))
		}
		_ = rc.Close()
	}
	log = buf.Bytes()
	if len(log) > maxLogBytes {
		log = log[len(log)-maxLogBytes:]
	}

	insp, err := cli.ContainerInspect(ctx, id, client.ContainerInspectOptions{})
	switch {
	case err != nil:
		notes = append(notes, fmt.Errorf("inspect: %w", err))
	case insp.Container.State == nil || !insp.Container.State.Running:
		notes = append(notes, errors.New("container not running: no JetStream state to read"))
	case insp.Container.Config == nil:
		notes = append(notes, errors.New("inspect: no container config"))
	case hostErr != nil:
		notes = append(notes, fmt.Errorf("docker host: %w", hostErr))
	default:
		url, err = brokerURL(insp.Container.Config.Cmd, insp.Container.NetworkSettings, host)
		if err != nil {
			notes = append(notes, err)
		}
	}
	return log, url, errors.Join(notes...)
}

// brokerURL is the client URL of a fixture's broker from its command (the --auth password Start
// gave it) and its published client port.
func brokerURL(cmd []string, ns *container.NetworkSettings, host string) (string, error) {
	i := slices.Index(cmd, "--auth")
	if i < 0 || i+1 >= len(cmd) {
		return "", errors.New("no --auth in the container's command")
	}
	var ports network.PortMap
	if ns != nil {
		ports = ns.Ports
	}
	bindings := ports[network.MustParsePort(clientPort)]
	if len(bindings) == 0 || bindings[0].HostPort == "" {
		return "", fmt.Errorf("no host port published for %s", clientPort)
	}
	return clientURL(cmd[i+1], host, bindings[0].HostPort), nil
}

// daemonHost is the host the Docker daemon publishes ports on, as Start's URL uses it.
func daemonHost(ctx context.Context) (string, error) {
	p, err := testcontainers.NewDockerProvider()
	if err != nil {
		return "", err
	}
	defer func() { _ = p.Close() }()
	return p.DaemonHost(ctx)
}
