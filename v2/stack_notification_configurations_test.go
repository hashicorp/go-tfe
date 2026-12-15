// Copyright IBM Corp. 2018, 2026
// SPDX-License-Identifier: MPL-2.0

package tfe

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/hashicorp/go-tfe/v2/api/models"
)

func TestStackNotificationConfigurations(t *testing.T) {
	const stackID = "stack-123"
	const notificationConfigurationsPath = "/api/v2/stacks/" + stackID + "/notification-configurations"

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != notificationConfigurationsPath {
			t.Errorf("expected path %q, got %q", notificationConfigurationsPath, r.URL.Path)
		}

		w.Header().Set("Content-Type", ContentTypeJSONAPI)
		switch r.Method {
		case http.MethodGet:
			w.WriteHeader(http.StatusOK)
			_, err := w.Write([]byte(`{"data":[{"type":"notification-configurations","id":"nc-123","attributes":{"destination-type":"email","enabled":true,"name":"stack notifications"},"relationships":{"subscribable":{"data":{"type":"stacks","id":"stack-123"}}}}]}`))
			if err != nil {
				t.Errorf("write list response: %v", err)
			}
		case http.MethodPost:
			var payload struct {
				Data struct {
					Relationships struct {
						Subscribable struct {
							Data struct {
								ID   string `json:"id"`
								Type string `json:"type"`
							} `json:"data"`
						} `json:"subscribable"`
					} `json:"relationships"`
				} `json:"data"`
			}
			if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
				t.Errorf("decode create request: %v", err)
			} else if payload.Data.Relationships.Subscribable.Data.ID != stackID ||
				payload.Data.Relationships.Subscribable.Data.Type != "stacks" {
				t.Errorf("expected stacks relationship for %q, got %#v", stackID, payload.Data.Relationships.Subscribable.Data)
			}

			w.WriteHeader(http.StatusCreated)
			_, err := w.Write([]byte(`{"data":{"type":"notification-configurations","id":"nc-123","attributes":{"destination-type":"email","enabled":true,"name":"stack notifications"},"relationships":{"subscribable":{"data":{"type":"stacks","id":"stack-123"}}}}}`))
			if err != nil {
				t.Errorf("write create response: %v", err)
			}
		default:
			t.Errorf("unexpected method %s", r.Method)
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	}))
	defer server.Close()

	client, err := NewClient(&Config{Address: server.URL, Token: "test-token"})
	if err != nil {
		t.Fatalf("create client: %v", err)
	}

	notifications, err := client.API.Stacks().ByStack_id(stackID).NotificationConfigurations().Get(context.Background(), nil)
	if err != nil {
		t.Fatalf("list stack notification configurations: %v", err)
	}
	if len(notifications.GetData()) != 1 {
		t.Fatalf("expected one notification configuration, got %d", len(notifications.GetData()))
	}

	subscribable := notifications.GetData()[0].GetRelationships().GetSubscribable().GetData()
	if subscribable.GetId() == nil || *subscribable.GetId() != stackID {
		t.Fatalf("expected decoded stack ID %q, got %v", stackID, subscribable.GetId())
	}
	if subscribable.GetTypeEscaped() == nil ||
		*subscribable.GetTypeEscaped() != models.STACKS_SUBSCRIBABLEIDENTIFIER_TYPE {
		t.Fatalf("expected decoded stacks relationship type, got %v", subscribable.GetTypeEscaped())
	}

	stackData := models.NewSubscribableIdentifier()
	stackIDValue := stackID
	stackData.SetId(&stackIDValue)
	stackType := models.STACKS_SUBSCRIBABLEIDENTIFIER_TYPE
	stackData.SetTypeEscaped(&stackType)
	subscribableRelationship := models.NewSubscribableHasOne()
	subscribableRelationship.SetData(stackData)
	relationships := models.NewNotificationConfigurations_relationships()
	relationships.SetSubscribable(subscribableRelationship)
	attributes := models.NewNotificationConfigurations_attributes()
	name := "stack notifications"
	enabled := true
	destinationType := models.EMAIL_NOTIFICATIONCONFIGURATIONS_ATTRIBUTES_DESTINATIONTYPE
	attributes.SetName(&name)
	attributes.SetEnabled(&enabled)
	attributes.SetDestinationType(&destinationType)
	notification := models.NewNotificationConfigurations()
	notificationType := models.NOTIFICATIONCONFIGURATIONS_NOTIFICATIONCONFIGURATIONS_TYPE
	notification.SetTypeEscaped(&notificationType)
	notification.SetAttributes(attributes)
	notification.SetRelationships(relationships)
	requestBody := models.NewNotificationConfigurationsEnvelope()
	requestBody.SetData(notification)

	_, err = client.API.Stacks().ByStack_id(stackID).NotificationConfigurations().Post(context.Background(), requestBody, nil)
	if err != nil {
		t.Fatalf("create stack notification configuration: %v", err)
	}
}
