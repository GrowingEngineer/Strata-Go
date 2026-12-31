package mqx

import "testing"

func TestTopicFor(t *testing.T) {
	t.Setenv("KAFKA_TOPIC_PREFIX", "")
	if got, want := TopicFor("workflow.process.completed.v1"), "platform.workflow.process.completed.v1"; got != want {
		t.Fatalf("默认前缀拼接 = %q, want %q", got, want)
	}

	t.Setenv("KAFKA_TOPIC_PREFIX", " staging. ")
	if got, want := TopicFor("workflow.task.created.v1"), "staging.workflow.task.created.v1"; got != want {
		t.Fatalf("自定义前缀拼接 = %q, want %q", got, want)
	}
}
