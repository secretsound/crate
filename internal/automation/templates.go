package automation

import "encoding/json"

// Template is a starter automation. The UI localizes Name/Description by
// ID and asks the user to fill in the blanks (empty IDs) before saving.
type Template struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Icon        string `json:"icon"`
	Rule        Rule   `json:"rule"`
}

func raw(v any) json.RawMessage {
	b, _ := json.Marshal(v)
	return b
}

// Templates returns the built-in starter automations.
func Templates() []Template {
	return []Template{
		{
			ID: "expiry-reminder", Icon: "calendar-clock",
			Name:        "Remind me 30 days before anything expires",
			Description: "Get a heads-up a month before a passport, insurance or warranty runs out.",
			Rule: Rule{
				Name: "Expiry reminder", Enabled: true,
				Trigger: Trigger{Type: TriggerDateReached, Field: "expiry_date", Offset: "-30d"},
				Actions: []Action{{ID: "a1", Type: ActionNotify, Params: raw(map[string]any{
					"userIds": []string{}, "priority": "high",
					"title":   "{{document.title}} expires in {{reminder.daysLeft}} days",
					"message": "It expires on {{reminder.date}}. Time to renew?",
				})}},
			},
		},
		{
			ID: "tag-bills", Icon: "receipt",
			Name:        "Tag bills from a sender and notify me",
			Description: "When a document from a sender you choose arrives, tag it and send a notification.",
			Rule: Rule{
				Name: "Bills from a sender", Enabled: true,
				Trigger: Trigger{Type: TriggerDocumentAdded},
				Conditions: Node{Op: "and", Items: []Node{
					{Field: FieldCorrespondent, Operator: "is", Value: raw([]string{})},
				}},
				Actions: []Action{
					{ID: "a1", Type: ActionAddTags, Params: raw(map[string]any{"tagIds": []string{}})},
					{ID: "a2", Type: ActionNotify, Params: raw(map[string]any{
						"userIds": []string{},
						"title":   "New bill from {{document.correspondent}}",
						"message": "{{document.title}}",
					})},
				},
			},
		},
		{
			ID: "family-inbox", Icon: "users",
			Name:        "Notify family when a new document lands in Inbox",
			Description: "Everyone gets an in-app and push notification for new, unfiled documents.",
			Rule: Rule{
				Name: "New document in Inbox", Enabled: true,
				Trigger: Trigger{Type: TriggerDocumentAdded},
				Conditions: Node{Op: "and", Items: []Node{
					{Field: FieldFolder, Operator: "isEmpty"},
				}},
				Actions: []Action{{ID: "a1", Type: ActionNotify, Params: raw(map[string]any{
					"allUsers": true,
					"title":    "New in Inbox: {{document.title}}",
					"message":  "Added from {{document.source}}. Take a look when you have a minute.",
				})}},
			},
		},
		{
			ID: "failures-ntfy", Icon: "triangle-alert",
			Name:        "Send processing failures to ntfy",
			Description: "Push a message to your ntfy topic whenever a document can't be processed.",
			Rule: Rule{
				Name: "Processing failures", Enabled: true,
				Trigger: Trigger{Type: TriggerProcessingFailed},
				Actions: []Action{{ID: "a1", Type: ActionNotify, Params: raw(map[string]any{
					"destinationId": "", "priority": "high",
					"title":   "Couldn't process {{document.filename}}",
					"message": "{{error}}",
				})}},
			},
		},
		{
			ID: "weekly-digest", Icon: "newspaper",
			Name:        "Weekly digest of new documents",
			Description: "Every Monday morning, a list of everything added in the past week.",
			Rule: Rule{
				Name: "Weekly digest", Enabled: true,
				Trigger: Trigger{Type: TriggerSchedule, Cron: "0 8 * * 1", Mode: ModeDigest},
				Actions: []Action{{ID: "a1", Type: ActionNotify, Params: raw(map[string]any{
					"userIds": []string{},
					"title":   "{{count}} new documents this week",
					"message": "{{documents}}",
				})}},
			},
		},
	}
}
