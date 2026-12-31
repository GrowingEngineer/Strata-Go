package mqx

import (
	"os"
	"strings"
)

// DefaultTopicPrefix 是未设置 KAFKA_TOPIC_PREFIX 时的默认主题前缀。 | DefaultTopicPrefix is the default topic prefix when KAFKA_TOPIC_PREFIX is not set.
const DefaultTopicPrefix = "platform"

// TopicFor 按 Kafka Topic 命名口径拼装主题名：<prefix>.<name>。 | TopicFor Assemble the topic name according to the Kafka Topic naming specification: <prefix>.<name>.
//
//   - prefix 取环境变量 KAFKA_TOPIC_PREFIX（默认 platform），用于多环境隔离； | - prefix takes the environment variable KAFKA_TOPIC_PREFIX (default platform) for multi-environment isolation;
//   - name 形如 <域>.<事件>.v<版本>，域与 app/ 目录同名，例如 workflow.process.completed.v1。 | - name is in the format <domain>.<event>.v<version>, the domain is the same as the app/ directory, e.g., workflow.process.completed.v1.
//
// 返回值如 platform.workflow.process.completed.v1。 | Return values such as platform.workflow.process.completed.v1.
func TopicFor(name string) string {
	prefix := strings.Trim(strings.TrimSpace(os.Getenv("KAFKA_TOPIC_PREFIX")), ".")
	if prefix == "" {
		prefix = DefaultTopicPrefix
	}
	return prefix + "." + strings.Trim(name, ".")
}
