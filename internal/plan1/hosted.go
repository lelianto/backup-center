package plan1

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"time"
)

const maxProviderResponse = 4 << 20

var providerID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,127}$`)

type metadataAPI struct {
	base  string
	token string
}

func (api metadataAPI) get(ctx context.Context, path, resource string, result any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, api.base+path, nil)
	if err != nil {
		return fmt.Errorf("invalid provider request for %s", resource)
	}
	req.Header.Set("Authorization", "Bearer "+api.token)
	req.Header.Set("Accept", "application/json")
	client := http.Client{Timeout: 20 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	resp, err := client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf("provider request failed for %s", resource)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("provider request failed for %s (HTTP %d)", resource, resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxProviderResponse+1))
	if err != nil || len(body) > maxProviderResponse || json.Unmarshal(body, result) != nil {
		return fmt.Errorf("invalid or oversized provider response for %s", resource)
	}
	return nil
}

// ExportSupabaseInventory collects project, bucket, and function descriptors.
func ExportSupabaseInventory(ctx context.Context, ref, token string) (ProviderBundle, error) {
	if !providerID.MatchString(ref) || token == "" {
		return ProviderBundle{}, errors.New("Supabase metadata requires DBRAFT_SUPABASE_PROJECT_REF and DBRAFT_SUPABASE_API_TOKEN")
	}
	api := metadataAPI{"https://api.supabase.com/v1", token}
	path := "/projects/" + ref
	var project struct {
		Ref    string `json:"ref"`
		Name   string `json:"name"`
		Region string `json:"region"`
	}
	var buckets []struct {
		ID     string `json:"id"`
		Name   string `json:"name"`
		Public bool   `json:"public"`
	}
	var functions []struct {
		Slug      string `json:"slug"`
		Name      string `json:"name"`
		Version   int    `json:"version"`
		VerifyJWT bool   `json:"verify_jwt"`
	}
	if err := api.get(ctx, path, "Supabase project", &project); err != nil {
		return ProviderBundle{}, err
	}
	if project.Ref != ref {
		return ProviderBundle{}, errors.New("Supabase response did not match the configured project")
	}
	if err := api.get(ctx, path+"/storage/buckets", "Supabase buckets", &buckets); err != nil {
		return ProviderBundle{}, err
	}
	if err := api.get(ctx, path+"/functions", "Supabase functions", &functions); err != nil {
		return ProviderBundle{}, err
	}
	if buckets == nil || functions == nil {
		return ProviderBundle{}, errors.New("Supabase response did not contain inventory lists")
	}
	return finalizeBundle("supabase", map[string]any{
		"project": project, "storage_buckets": buckets, "edge_functions": functions,
	}, []string{
		"Inventory excludes Auth users, Storage objects and contents, function source and secrets, and webhook and cron configuration.",
		"Control-plane inventory is collected separately from the database snapshot.",
	})
}

type neonAPI struct {
	metadataAPI
	project string
}

// ExportNeonInventory collects a project's branch, role, and compute inventory.
func ExportNeonInventory(ctx context.Context, project, token string) (ProviderBundle, error) {
	if !providerID.MatchString(project) || token == "" {
		return ProviderBundle{}, errors.New("Neon metadata requires DBRAFT_NEON_PROJECT_ID and DBRAFT_NEON_API_KEY")
	}
	return ExportNeonMetadata(ctx, neonAPI{metadataAPI{"https://console.neon.tech/api/v2", token}, project})
}

func (api neonAPI) FetchProjectMetadata(ctx context.Context) (NeonSnapshot, error) {
	path := "/projects/" + api.project
	snapshot := NeonSnapshot{ProjectID: api.project, Branches: []string{}, Roles: []string{}, Endpoints: []string{}}
	cursor := ""
	seenCursors := map[string]bool{}
	seenBranches := map[string]bool{}
	for {
		var page struct {
			Branches   []struct{ ID string } `json:"branches"`
			Pagination struct{ Next string } `json:"pagination"`
		}
		if err := api.get(ctx, path+"/branches?"+url.Values{"cursor": {cursor}}.Encode(), "Neon branches", &page); err != nil {
			return NeonSnapshot{}, err
		}
		if page.Branches == nil {
			return NeonSnapshot{}, errors.New("Neon response did not contain branches")
		}
		for _, branch := range page.Branches {
			if !providerID.MatchString(branch.ID) || seenBranches[branch.ID] {
				return NeonSnapshot{}, errors.New("invalid or repeated Neon branch ID")
			}
			seenBranches[branch.ID] = true
			snapshot.Branches = append(snapshot.Branches, branch.ID)
		}
		cursor = page.Pagination.Next
		if cursor == "" {
			break
		}
		if seenCursors[cursor] {
			return NeonSnapshot{}, errors.New("repeated Neon pagination cursor")
		}
		seenCursors[cursor] = true
	}
	for _, branch := range snapshot.Branches {
		var result struct {
			Roles []struct{ Name string } `json:"roles"`
		}
		if err := api.get(ctx, path+"/branches/"+branch+"/roles", "Neon roles", &result); err != nil {
			return NeonSnapshot{}, err
		}
		if result.Roles == nil {
			return NeonSnapshot{}, errors.New("Neon response did not contain roles")
		}
		for _, role := range result.Roles {
			snapshot.Roles = append(snapshot.Roles, branch+"/"+role.Name)
		}
	}
	var result struct {
		Endpoints []struct {
			ID     string `json:"id"`
			Branch string `json:"branch_id"`
		} `json:"endpoints"`
	}
	if err := api.get(ctx, path+"/endpoints", "Neon endpoints", &result); err != nil {
		return NeonSnapshot{}, err
	}
	if result.Endpoints == nil {
		return NeonSnapshot{}, errors.New("Neon response did not contain endpoints")
	}
	for _, endpoint := range result.Endpoints {
		snapshot.Endpoints = append(snapshot.Endpoints, endpoint.Branch+"/"+endpoint.ID)
	}
	sort.Strings(snapshot.Branches)
	sort.Strings(snapshot.Roles)
	sort.Strings(snapshot.Endpoints)
	return snapshot, nil
}
