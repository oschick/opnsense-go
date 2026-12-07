package udpbroadcastrelay

import (
	"context"
	"errors"
	"fmt"

	"github.com/browningluke/opnsense-go/pkg/api"
	"github.com/browningluke/opnsense-go/pkg/errs"
)

// The write actions of the os-udpbroadcastrelay settings controller are hand-written plugin code. They save the
// model and answer with the result of service/reload, so success is {"result":"OK","function":"reload"} for add, set
// and del, and a failure is {"result":"failed","validations":{...}}. The service is reloaded by the action itself;
// there is no separate reconfigure call. See schema/udpbroadcastrelay.yml.

type writeResult struct {
	Result      string                 `json:"result"`
	Validations map[string]interface{} `json:"validations,omitempty"`
}

func (c *Controller) write(ctx context.Context, endpoint string, resource *Relay, id string) (*writeResult, error) {
	opts := api.RPCOpts{
		BaseEndpoint:   endpoint,
		Method:         "POST",
		PathParameters: []string{},
	}
	if id != "" {
		opts.PathParameters = []string{id}
	}
	if resource != nil {
		opts.BodyParameters = map[string]interface{}{RelayOpts.Monad: resource}
	}
	return api.Call(c.Client(), ctx, opts, &writeResult{})
}

func checkWrite(res *writeResult, err error) error {
	if err != nil {
		return err
	}
	if res.Result == "not found" {
		return errs.NewNotFoundError()
	}
	if res.Result != "OK" {
		return fmt.Errorf("resource not changed. result: %s. errors: %s", res.Result, res.Validations)
	}
	return nil
}

// AddRelay creates a relay and returns its UUID. The add action does not return one, so the relay is looked up by
// its InstanceID, which the plugin keeps unique. The plugin saves the config before it reloads the service, so a
// reload that fails without validation errors leaves a stored relay: its UUID is returned together with the error.
func (c *Controller) AddRelay(ctx context.Context, resource *Relay) (string, error) {
	res, err := c.write(ctx, RelayOpts.AddEndpoint, resource, "")
	if err != nil {
		return "", err
	}
	writeErr := checkWrite(res, nil)
	if writeErr != nil && len(res.Validations) > 0 {
		return "", writeErr
	}
	rows, err := c.RelaySearch(ctx)
	if err != nil {
		return "", errors.Join(writeErr, err)
	}
	var found []string
	for _, row := range rows.Rows {
		if row.InstanceID == resource.InstanceID {
			found = append(found, row.Id)
		}
	}
	switch len(found) {
	case 1:
		return found[0], writeErr
	case 0:
		return "", errors.Join(writeErr, fmt.Errorf("relay with instance id %s not found after add", resource.InstanceID))
	default:
		return "", errors.Join(writeErr, fmt.Errorf("%d relays with instance id %s found after add", len(found), resource.InstanceID))
	}
}

func (c *Controller) UpdateRelay(ctx context.Context, id string, resource *Relay) error {
	return checkWrite(c.write(ctx, RelayOpts.UpdateEndpoint, resource, id))
}

func (c *Controller) DeleteRelay(ctx context.Context, id string) error {
	return checkWrite(c.write(ctx, RelayOpts.DeleteEndpoint, nil, id))
}
