package main

import (
	"os/exec"
	"strings"
	"testing"
)

func TestEmbeddedExistingDeploymentRemoteScriptsPassBashSyntax(t *testing.T) {
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("bash is not installed on this test host")
	}
	scripts := map[string]string{
		"target package preflight": targetPreflightScript,
		"management HTTPS bind preflight": managementBindPreflightScript,
		"same-host backup verification": existingOperationBackupVerifyScript,
		"release stage inspection": existingOperationStageInspectScript,
		"release stage upload": existingOperationStageUploadScript,
		"payload preparation": existingOperationPayloadPrepareScript,
		"payload inspection": existingOperationPayloadInspectScript,
		"inactive release publication": existingOperationPublishReleaseScript,
		"inactive release inspection": existingOperationInspectPublishedReleaseScript,
		"service quiescence": existingOperationServiceQuiescenceScript,
		"rollback-input capture": existingOperationRollbackInputsScript,
		"rollback-input inspection": existingOperationRollbackInputsInspectScript,
		"read-only activation baseline inspection": existingOperationActivationInspectScript,
		"activation transaction": existingOperationActivationTransactionScript,
		"read-only interrupted activation transaction inspection": existingOperationActivationTransactionInspectScript,
		"final stopped-service rollback snapshot": existingOperationFinalBackupScript,
		"read-only final rollback snapshot inspection": existingOperationFinalBackupInspectScript,
		"Master HTTPS bearer request": remoteMasterHTTPSCommandWithBearer(`curl --config "$authorization_file" --data-binary @- "https://$url_host:$https_port/api/v1/setup/pki-audit/receipt"`),
	}
	for name, script := range scripts {
		t.Run(name, func(t *testing.T) {
			command := exec.Command(bash, "-n")
			command.Stdin = strings.NewReader(script)
			if output, err := command.CombinedOutput(); err != nil {
				t.Fatalf("embedded remote script has invalid bash syntax: %v\n%s", err, output)
			}
		})
	}
}
