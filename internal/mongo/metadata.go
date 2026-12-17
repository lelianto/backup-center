package mongo

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"regexp"
	"strings"

	"github.com/lelianto/dbraft/internal/plan1"
)

var databaseURI = regexp.MustCompile(`^mongodb(\+srv)?://[^/?#]+/[^/?#]+([?][^#]*)?$`)

type Inspector struct{}

func (Inspector) Inspect(ctx context.Context) (plan1.MongoSnapshot, error) {
	path, err := configFile()
	if err != nil {
		return plan1.MongoSnapshot{}, err
	}
	file, err := os.Open(path)
	if err != nil {
		return plan1.MongoSnapshot{}, errors.New("cannot read MongoDB metadata config")
	}
	defer file.Close()
	const maxConfig = 16 << 10
	data, err := io.ReadAll(io.LimitReader(file, maxConfig+1))
	if err != nil || len(data) > maxConfig {
		return plan1.MongoSnapshot{}, errors.New("invalid or oversized MongoDB metadata config")
	}
	uri, err := metadataURI(string(data))
	if err != nil {
		return plan1.MongoSnapshot{}, err
	}

	cmd := exec.CommandContext(ctx, "mongosh", "--nodb", "--quiet", "--norc", "--eval", inspectScript)
	cmd.Env = append(os.Environ(), "DBRAFT_INSPECT_URI="+uri)
	output, err := cmd.StdoutPipe()
	if err != nil {
		return plan1.MongoSnapshot{}, err
	}
	if err := cmd.Start(); err != nil {
		return plan1.MongoSnapshot{}, fmt.Errorf("start mongosh metadata inspection: %w", err)
	}
	const maxOutput = 4 << 20
	raw, readErr := io.ReadAll(io.LimitReader(output, maxOutput+1))
	if readErr != nil || len(raw) > maxOutput {
		_ = cmd.Process.Kill()
	}
	waitErr := cmd.Wait()
	if ctx.Err() != nil {
		return plan1.MongoSnapshot{}, ctx.Err()
	}
	if readErr != nil || waitErr != nil || len(raw) > maxOutput {
		return plan1.MongoSnapshot{}, errors.New("MongoDB metadata inspection failed or exceeded output limit")
	}
	var result plan1.MongoSnapshot
	if json.Unmarshal(raw, &result) != nil || result.Database == "" {
		return plan1.MongoSnapshot{}, errors.New("invalid MongoDB metadata inspection result")
	}
	return result, nil
}

func metadataURI(config string) (string, error) {
	var uri string
	invalid := errors.New("MongoDB metadata requires a URI-only config with an explicit database in the URI")
	for _, line := range strings.Split(config, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		value, found := strings.CutPrefix(line, "uri:")
		if !found || uri != "" {
			return "", invalid
		}
		value = strings.TrimSpace(value)
		if strings.HasPrefix(value, `"`) {
			if json.Unmarshal([]byte(value), &uri) != nil {
				return "", invalid
			}
		} else {
			uri = value
		}
		if !databaseURI.MatchString(uri) || strings.ContainsAny(uri, " \t\r\n") {
			return "", invalid
		}
	}
	if uri == "" {
		return "", invalid
	}
	return uri, nil
}

const inspectScript = `
const source = connect(process.env.DBRAFT_INSPECT_URI);
const result = {database: source.getName(), collections: [], indexes: Object.create(null),
                validators: Object.create(null), views: [], timeSeriesCollections: []};
for (const info of source.getCollectionInfos().sort((a, b) => a.name.localeCompare(b.name))) {
  if (info.name.startsWith("system.")) continue;
  if (info.type === "view") {
    result.views.push(info.name);
    continue;
  }
  result.collections.push(info.name);
  if (info.type === "timeseries" || info.options?.timeseries) result.timeSeriesCollections.push(info.name);
  result.indexes[info.name] = source.getCollection(info.name).getIndexes().map(index => index.name).sort();
  if (info.options?.validator) result.validators[info.name] = EJSON.stringify(info.options.validator);
}
print(JSON.stringify(result));
`
