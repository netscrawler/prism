package config

import "support_bot/internal/connection"

// ConnectionEntries возвращает включённые источники из конфигурации в порядке импорта.
func (c Config) ConnectionEntries() []connection.Entry {
	var entries []connection.Entry

	entries = connection.AppendEntries(
		entries,
		connection.Postgres,
		c.Databases,
	)
	entries = connection.AppendEntries(entries, connection.Grafana, c.Grafana)
	entries = connection.AppendEntries(
		entries,
		connection.Prometheus,
		c.Prometheus,
	)
	entries = connection.AppendEntries(entries, connection.Zabbix, c.Zabbix)
	entries = connection.AppendEntries(entries, connection.HTTP, c.HTTPSources)

	if c.MetabaseDomain != "" {
		entries = append(entries, connection.Entry{
			Kind:   connection.Metabase,
			Name:   connection.DefaultName,
			Config: connection.MetabaseConfig{Domain: c.MetabaseDomain},
		})
	}

	if c.Jira.JiraHost != "" {
		entries = append(entries, connection.Entry{
			Kind:   connection.Jira,
			Name:   connection.DefaultName,
			Config: c.Jira,
		})
	}

	if c.AppMetrica.OAuthToken != "" {
		entries = append(entries, connection.Entry{
			Kind:   connection.AppMetrica,
			Name:   connection.DefaultName,
			Config: c.AppMetrica,
		})
	}

	return entries
}
