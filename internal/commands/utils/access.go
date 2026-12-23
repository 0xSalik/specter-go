package utils

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/bwmarrin/discordgo"

	"github.com/0xSalik/specter/internal/core"
	"github.com/0xSalik/specter/internal/db/queries"
)

// accessGroups is the canonical command-group list for access rules,
// mirroring the dashboard (which inserts "music" only when the module is
// enabled).
func accessGroups(musicEnabled bool) []string {
	groups := []string{"moderation", "fun", "levels", "user", "voice", "reactionroles", "settings", "system"}
	if musicEnabled {
		groups = []string{"moderation", "fun", "music", "levels", "user", "voice", "reactionroles", "settings", "system"}
	}
	return groups
}

func groupChoices(musicEnabled bool) []*discordgo.ApplicationCommandOptionChoice {
	groups := accessGroups(musicEnabled)
	choices := make([]*discordgo.ApplicationCommandOptionChoice, 0, len(groups))
	for _, g := range groups {
		choices = append(choices, &discordgo.ApplicationCommandOptionChoice{Name: g, Value: g})
	}
	return choices
}

func registerAccess(r *core.Router, musicEnabled bool) {
	groupOpt := func(required bool) *discordgo.ApplicationCommandOption {
		return &discordgo.ApplicationCommandOption{
			Type: discordgo.ApplicationCommandOptionString, Name: "group",
			Description: "Command group", Required: required, Choices: groupChoices(musicEnabled),
		}
	}
	roleOpt := &discordgo.ApplicationCommandOption{
		Type: discordgo.ApplicationCommandOptionRole, Name: "role", Description: "Role the rule applies to",
	}
	userOpt := &discordgo.ApplicationCommandOption{
		Type: discordgo.ApplicationCommandOptionUser, Name: "user", Description: "User the rule applies to",
	}
	allowedOpt := &discordgo.ApplicationCommandOption{
		Type: discordgo.ApplicationCommandOptionBoolean, Name: "allowed", Required: true,
		Description: "true = allow, false = deny",
	}

	r.Register(core.Command{
		Group: "settings", RequiredPerm: discordgo.PermissionManageServer, Handler: handleAccess,
		Def: &discordgo.ApplicationCommand{
			Name: "access", Description: "Manage per-group command access rules (mirrors the dashboard)",
			Options: []*discordgo.ApplicationCommandOption{
				{Type: discordgo.ApplicationCommandOptionSubCommand, Name: "list", Description: "List access rules",
					Options: []*discordgo.ApplicationCommandOption{groupOpt(false)}},
				// NOTE: required options must precede optional ones or Discord
				// rejects the whole command registration (50035). So allowed
				// (required) comes before role/user (optional).
				{Type: discordgo.ApplicationCommandOptionSubCommand, Name: "set", Description: "Allow or deny a role/user for a command group",
					Options: []*discordgo.ApplicationCommandOption{groupOpt(true), allowedOpt, roleOpt, userOpt}},
				{Type: discordgo.ApplicationCommandOptionSubCommand, Name: "remove", Description: "Remove an access rule",
					Options: []*discordgo.ApplicationCommandOption{groupOpt(true), roleOpt, userOpt}},
			},
		},
	})
}

func handleAccess(c *core.Context) {
	switch c.SubCommand {
	case "list":
		accessList(c)
	case "set":
		accessSet(c)
	case "remove":
		accessRemove(c)
	default:
		_ = c.Errorf("Unknown access subcommand. Use /access list, /access set, or /access remove.", nil)
	}
}

// parseAccessTarget resolves exactly one of the role/user options.
func parseAccessTarget(c *core.Context) (entityType, entityID string, ok bool) {
	role := c.RoleOpt("role")
	user := c.UserOpt("user")
	if (role == nil) == (user == nil) {
		_ = c.Errorf("Provide exactly one of `role` or `user`.", nil)
		return "", "", false
	}
	if role != nil {
		return "role", role.ID, true
	}
	return "user", user.ID, true
}

func entityMention(entityType, entityID string) string {
	if entityType == "role" {
		return "<@&" + entityID + ">"
	}
	return "<@" + entityID + ">"
}

func accessSet(c *core.Context) {
	group := c.StringOpt("group", "")
	if group == "" || !c.HasOpt("allowed") {
		_ = c.Errorf("A group and an allow/deny choice are required.", nil)
		return
	}
	entityType, entityID, ok := parseAccessTarget(c)
	if !ok {
		return
	}
	allowed := c.BoolOpt("allowed", true)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	rule := queries.AccessRule{
		GuildID:      c.GuildID,
		CommandGroup: group,
		EntityType:   entityType,
		EntityID:     entityID,
		Allowed:      allowed,
	}
	if err := c.Store.SetAccessRule(ctx, rule); err != nil {
		_ = c.Errorf("Failed to save the access rule.", err)
		return
	}

	decision := "denied"
	if allowed {
		decision = "allowed"
	}
	_ = c.Reply(c.Embed().Title("Access Rule Saved").AsSuccess().
		Field("Group", group, true).
		Field("Entity", entityMention(entityType, entityID), true).
		Field("Access", decision, true).Build())
}

func accessRemove(c *core.Context) {
	group := c.StringOpt("group", "")
	if group == "" {
		_ = c.Errorf("A group is required.", nil)
		return
	}
	entityType, entityID, ok := parseAccessTarget(c)
	if !ok {
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	rules, err := c.Store.ListAccessRules(ctx, c.GuildID, group)
	if err != nil {
		_ = c.Errorf("Failed to load access rules.", err)
		return
	}
	found := false
	for _, r := range rules {
		if r.EntityType == entityType && r.EntityID == entityID {
			found = true
			break
		}
	}
	if !found {
		_ = c.Errorf(fmt.Sprintf("No %s rule for %s exists in group %q.", entityType, entityMention(entityType, entityID), group), nil)
		return
	}
	if err := c.Store.DeleteAccessRule(ctx, c.GuildID, group, entityType, entityID); err != nil {
		_ = c.Errorf("Failed to remove the access rule.", err)
		return
	}
	_ = c.Reply(c.Embed().Title("Access Rule Removed").AsSuccess().
		Field("Group", group, true).
		Field("Entity", entityMention(entityType, entityID), true).Build())
}

func accessList(c *core.Context) {
	group := c.StringOpt("group", "")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	var rules []queries.AccessRule
	var err error
	if group != "" {
		rules, err = c.Store.ListAccessRules(ctx, c.GuildID, group)
	} else {
		rules, err = c.Store.ListAllAccessRules(ctx, c.GuildID)
	}
	if err != nil {
		_ = c.Errorf("Failed to load access rules.", err)
		return
	}

	b := c.Embed().Title("Access Control Rules")
	if len(rules) == 0 {
		b.Description("No custom rules. Commands fall back to Discord permissions. Use `/access set` or the dashboard to add rules.")
		_ = c.Reply(b.Build())
		return
	}

	byGroup := map[string][]queries.AccessRule{}
	var groupNames []string
	for _, r := range rules {
		if _, seen := byGroup[r.CommandGroup]; !seen {
			groupNames = append(groupNames, r.CommandGroup)
		}
		byGroup[r.CommandGroup] = append(byGroup[r.CommandGroup], r)
	}
	sort.Strings(groupNames)

	for _, g := range groupNames {
		groupRules := byGroup[g]
		sort.Slice(groupRules, func(i, j int) bool {
			if groupRules[i].EntityType != groupRules[j].EntityType {
				return groupRules[i].EntityType < groupRules[j].EntityType
			}
			return groupRules[i].EntityID < groupRules[j].EntityID
		})
		var lines []string
		for i, r := range groupRules {
			if i >= 12 {
				lines = append(lines, fmt.Sprintf("…and %d more", len(groupRules)-i))
				break
			}
			decision := "deny"
			if r.Allowed {
				decision = "allow"
			}
			lines = append(lines, fmt.Sprintf("%s: %s", entityMention(r.EntityType, r.EntityID), decision))
		}
		b.Field(g, strings.Join(lines, "\n"), false)
	}
	b.Footer("Administrators always pass. A deny rule wins over allow rules. Manage more in the dashboard's Access page.")
	_ = c.Reply(b.Build())
}
