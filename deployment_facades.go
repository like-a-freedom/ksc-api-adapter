package kscapiadapter

import (
	"context"
	jsontext "encoding/json/jsontext"
	"slices"
	"strings"

	"github.com/like-a-freedom/ksc-api-adapter/internal/kscapi"
	"github.com/like-a-freedom/ksc-api-adapter/internal/telemetry"
)

const (
	deploymentAssignmentTargetLimit = 100
	// deploymentTaskRunCommitRPCs covers Tasks.GetTaskGroup and Tasks.RunTask.
	deploymentTaskRunCommitRPCs = 2
	// manualInstallationCommitAndVerifyRPCs covers 1 AddTask call plus 6 verification reads:
	// GetTaskGroup, GetTask, GetTaskData, GetTaskStartEvent, GetTaskStatistics2, and GetPackageInfo2.
	manualInstallationCommitAndVerifyRPCs = 7
)

type Deployments struct{ client *Client }

func (c *Client) Deployments() *Deployments { return &Deployments{client: c} }

func (d *Deployments) Package(ctx context.Context, ref ResourceRef) (DeploymentPackage, error) {
	if d == nil || d.client == nil || ref.IsZero() {
		return DeploymentPackage{}, apiError(ErrInvalidRequest, "package reference is required", nil)
	}
	c := d.client
	id, ok := c.VerifyIntResourceRef(ref.String(), RefKindPackage)
	if !ok {
		return DeploymentPackage{}, invalidReference()
	}
	var result DeploymentPackage
	err := c.runExtOp(ctx, OpGetDeploymentPackage, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var readErr error
		result, readErr = d.readPackage(ctx, b, int64(id), ref)
		return readErr
	})
	if err != nil {
		return DeploymentPackage{}, upstreamError("could not read deployment package", err)
	}
	return result, nil
}

func (d *Deployments) Task(ctx context.Context, ref ResourceRef) (TaskDeployment, error) {
	if d == nil || d.client == nil || ref.IsZero() {
		return TaskDeployment{}, apiError(ErrInvalidRequest, "task reference is required", nil)
	}
	c := d.client
	id, ok := c.VerifyResourceRef(ref.String(), RefKindTask)
	if !ok {
		return TaskDeployment{}, invalidReference()
	}
	var result TaskDeployment
	err := c.runExtOp(ctx, OpGetTaskDeployment, 0, func(ctx context.Context, b *kscapi.Budget, tr *telemetry.Trace) error {
		var readErr error
		result, readErr = d.readTask(ctx, b, tr, id, ref)
		return readErr
	})
	if err != nil {
		return TaskDeployment{}, upstreamError("could not read task deployment settings", err)
	}
	return result, nil
}

func (d *Deployments) PreviewTaskRun(ctx context.Context, ref ResourceRef, input DeploymentRunInput) (DeploymentRunPreview, error) {
	if err := validateDeploymentRunInput(input); err != nil {
		return DeploymentRunPreview{}, err
	}
	if d == nil || d.client == nil {
		return DeploymentRunPreview{}, configError("deployment operations require a configured client", nil)
	}
	c := d.client
	id, ok := c.VerifyResourceRef(ref.String(), RefKindTask)
	if !ok {
		return DeploymentRunPreview{}, invalidReference()
	}
	var result DeploymentRunPreview
	err := c.runExtOp(ctx, OpGetTaskDeployment, 0, func(ctx context.Context, b *kscapi.Budget, tr *telemetry.Trace) error {
		task, readErr := d.readTask(ctx, b, tr, id, ref)
		if readErr != nil {
			return readErr
		}
		result, readErr = d.previewTaskRunInScope(ctx, b, tr, task, input)
		return readErr
	})
	if err != nil {
		return DeploymentRunPreview{}, upstreamError("could not preview task run", err)
	}
	result.WouldBeAllowed = result.CanRun && d.authorizeDeploymentWrite(ctx, OpRunDeploymentTask, deploymentTaskTargetCount(result.Task.Assignment), &result.Task.Assignment, nil) == nil
	return result, nil
}

func (d *Deployments) RunTask(ctx context.Context, ref ResourceRef, input DeploymentRunInput, expectedETag string) error {
	if d == nil || d.client == nil {
		return configError("deployment operations require a configured client", nil)
	}
	if err := validateDeploymentRunInput(input); err != nil {
		return err
	}
	expected, err := ParseStrongETag(expectedETag)
	if err != nil {
		return apiError(ErrInvalidRequest, "a strong deployment preview ETag is required", nil)
	}
	c := d.client
	taskID, ok := c.VerifyResourceRef(ref.String(), RefKindTask)
	if !ok {
		return invalidReference()
	}
	err = c.runExtOp(ctx, OpRunDeploymentTask, 0, func(ctx context.Context, b *kscapi.Budget, tr *telemetry.Trace) error {
		task, readErr := d.readTask(ctx, b, tr, taskID, ref)
		if readErr != nil {
			return readErr
		}
		preview, previewErr := d.previewTaskRunInScope(ctx, b, tr, task, input)
		if previewErr != nil {
			return previewErr
		}
		actual, tagErr := ParseStrongETag(preview.ETag)
		if tagErr != nil || !actual.Equal(expected) {
			return &Error{Code: ErrPreconditionFailed, Message: "task assignment or settings changed since preview"}
		}
		if !preview.CanRun {
			return apiError(ErrInvalidRequest, "task scope or effect is not safe to run", nil)
		}
		if b.RemainingOrdinaryRPCs() < deploymentTaskRunCommitRPCs {
			return kscapi.ErrBudgetExceeded
		}
		currentGroup, groupErr := c.Tasks().currentGroup(ctx, b, OpGetTaskDeployment, taskID)
		if groupErr != nil {
			return groupErr
		}
		if !task.Assignment.hasTaskGroup || currentGroup != task.Assignment.taskGroupID {
			return &Error{Code: ErrPreconditionFailed, Message: "task group assignment changed since it was read"}
		}
		if authErr := d.authorizeDeploymentWrite(ctx, OpRunDeploymentTask, deploymentTaskTargetCount(task.Assignment), &task.Assignment, nil); authErr != nil {
			return authErr
		}
		return c.native.RunTask(ctx, b, taskID)
	})
	if err != nil {
		return upstreamError("could not run deployment task", err)
	}
	return nil
}

func (d *Deployments) PreviewManualInstallation(ctx context.Context, input ManualInstallationInput) (ManualInstallationPreview, error) {
	if d == nil || d.client == nil {
		return ManualInstallationPreview{}, configError("deployment operations require a configured client", nil)
	}
	if err := validateManualInstallationInput(input); err != nil {
		return ManualInstallationPreview{}, err
	}
	c := d.client
	var result ManualInstallationPreview
	err := c.runExtOp(ctx, OpGetDeploymentPackage, 0, func(ctx context.Context, b *kscapi.Budget, tr *telemetry.Trace) error {
		var readErr error
		result, readErr = d.previewManualInstallationInScope(ctx, b, tr, input)
		return readErr
	})
	if err != nil {
		return ManualInstallationPreview{}, upstreamError("could not preview manual installation", err)
	}
	result.WouldBeAllowed = result.CanCreate && d.authorizeDeploymentWrite(ctx, OpCreateManualInstallation, len(input.TargetRefs), nil, result.Targets) == nil
	return result, nil
}

func deploymentTaskTargetCount(assignment DeploymentAssignment) int {
	if assignment.Kind == "fixed_devices" && assignment.VerifiedCount != nil {
		return *assignment.VerifiedCount
	}
	return 0
}

func (d *Deployments) authorizeDeploymentWrite(ctx context.Context, operation Operation, targetCount int, assignment *DeploymentAssignment, targets []DeploymentTarget) error {
	descriptor, ok := LookupDescriptor(operation)
	if !ok || d == nil || d.client == nil {
		return configError("deployment operations require a configured client", nil)
	}
	intent := Intent{Operation: operation, Impact: descriptor.Impact, TargetGeneration: d.client.generation, TargetCount: targetCount}
	if assignment != nil && assignment.Kind == "group" {
		intent.RequestedGroup = assignment.GroupRef
		groupID := int(assignment.taskGroupID)
		intent.ResolvedGroupID = &groupID
	}
	if err := d.client.authorize(ctx, intent); err != nil {
		return err
	}
	seen := make(map[int]struct{})
	authorizeGroup := func(groupID int, ref GroupRef) error {
		if _, ok := seen[groupID]; ok {
			return nil
		}
		seen[groupID] = struct{}{}
		scoped := intent
		scoped.RequestedGroup = &ref
		scoped.ResolvedGroupID = &groupID
		return d.client.authorize(ctx, scoped)
	}
	if assignment != nil {
		groupIDs := append(slices.Clone(assignment.includedGroupIDs), assignment.excludedGroupIDs...)
		groupIDs = append(groupIDs, assignment.targetGroupIDs...)
		if assignment.Kind == "group" && assignment.taskGroupID >= 0 {
			seen[int(assignment.taskGroupID)] = struct{}{}
		} else if assignment.hasTaskGroup && assignment.taskGroupID >= 0 {
			groupIDs = append(groupIDs, int(assignment.taskGroupID))
		}
		if len(groupIDs) > 0 && !assignment.rootIDs.valid() {
			return apiError(ErrUpstreamError, "group roots were not verified", nil)
		}
		for _, groupID := range groupIDs {
			ref, err := groupRecordRefWithRoots(d.client.key, d.client.generation, groupID, assignment.rootIDs)
			if err != nil {
				return err
			}
			if err := authorizeGroup(groupID, ref); err != nil {
				return err
			}
		}
	}
	for _, target := range targets {
		if target.groupID == nil || target.GroupRef == nil {
			return apiError(ErrUpstreamError, "target group was not verified", nil)
		}
		if err := authorizeGroup(*target.groupID, *target.GroupRef); err != nil {
			return err
		}
	}
	return nil
}

func (d *Deployments) CreateManualInstallation(ctx context.Context, input ManualInstallationInput, expectedETag string) (ManualInstallationReceipt, error) {
	if d == nil || d.client == nil {
		return ManualInstallationReceipt{}, configError("deployment operations require a configured client", nil)
	}
	if err := validateManualInstallationInput(input); err != nil {
		return ManualInstallationReceipt{}, err
	}
	expected, err := ParseStrongETag(expectedETag)
	if err != nil {
		return ManualInstallationReceipt{}, apiError(ErrInvalidRequest, "a strong installation preview ETag is required", nil)
	}
	c := d.client
	var ref ResourceRef
	var receipt ManualInstallationReceipt
	err = c.runExtOp(ctx, OpCreateManualInstallation, 0, func(ctx context.Context, b *kscapi.Budget, tr *telemetry.Trace) error {
		preview, readErr := d.previewManualInstallationInScope(ctx, b, tr, input)
		if readErr != nil {
			return readErr
		}
		actual, tagErr := ParseStrongETag(preview.ETag)
		if tagErr != nil || !actual.Equal(expected) {
			return &Error{Code: ErrPreconditionFailed, Message: "package or target identity changed since preview"}
		}
		if !preview.CanCreate && preview.BlockingReason != "insufficient_rpc_budget" {
			return apiError(ErrInvalidRequest, "package and target scope are not compatible", nil)
		}
		if b.RemainingOrdinaryRPCs() < manualInstallationCommitAndVerifyRPCs {
			return kscapi.ErrBudgetExceeded
		}
		if authErr := d.authorizeDeploymentWrite(ctx, OpCreateManualInstallation, len(input.TargetRefs), nil, preview.Targets); authErr != nil {
			return authErr
		}
		packageID, ok := c.VerifyIntResourceRef(input.PackageRef.String(), RefKindPackage)
		if !ok {
			return invalidReference()
		}
		hosts := make([]any, 0, len(input.TargetRefs))
		targetHostNames := make([]string, 0, len(input.TargetRefs))
		for i, target := range input.TargetRefs {
			hostName, _, decodeErr := decodeDeviceRef(c.key, c.generation, target)
			if decodeErr != nil {
				return invalidReference()
			}
			if preview.Targets[i].AgentInstalled == nil || !*preview.Targets[i].AgentInstalled {
				return apiError(ErrInvalidRequest, "every target must have an installed Network Agent", nil)
			}
			hosts = append(hosts, map[string]any{"HostName": hostName, "Preliminary": false})
			targetHostNames = append(targetHostNames, hostName)
		}
		data := map[string]any{
			"TASKID_COMPONENT_NAME": "87",
			"TASKID_PRODUCT_NAME":   "1093",
			"TASKID_VERSION":        "1.0.0.0",
			"TASK_NAME":             "Remote Installation",
			"TASKSCH_TYPE":          0,
			"TASK_INFO_PARAMS": map[string]any{
				"DisplayName":                     input.Name,
				"PRTS_TASK_GROUPID":               -1,
				"PRTS_TASK_TARGET_COMPUTERS_TYPE": 1,
				"klprts-TaskScheduleSubtype":      256,
				"HostList":                        hosts,
			},
			"TASK_ADDITIONAL_PARAMS": map[string]any{
				"KLTSKDPL_PACKAGE_PRODUCT":              packageID,
				"KLTSK_RI_CHECK_OS":                     true,
				"KLTSK_RI_USE_NAGENT":                   true,
				"KLTSK_RI_USE_SHARE":                    false,
				"KLTSK_RI_USE_SHARE_SRV":                false,
				"KLTSK_RI_USE_SHARE_UA":                 false,
				"KLTSK_RU_REBOOT_IMMEDIATELY":           false,
				"KLTSK_RU_REBOOT_ASK_FOR_REBOOT":        false,
				"KLTSK_RU_FORCE_APPS_CLOSED":            false,
				"KLTSK_RU_REBOOT_ASK_FOR_REBOOT_PERIOD": 0,
				"KLTSK_RU_REBOOT_FORCE_REBOOT_PERIOD":   0,
			},
		}
		id, createErr := c.native.AddTask(ctx, b, data)
		if createErr != nil {
			return createErr
		}
		ref, createErr = c.EncodeResourceRef(RefKindTask, id)
		if createErr != nil {
			return createErr
		}
		stats, verifyErr := d.verifyCreatedManualInstallation(ctx, b, id, input, preview, int64(packageID), targetHostNames)
		if verifyErr != nil {
			return &Error{Code: ErrOutcomeUnknown, Outcome: OutcomeUnknown, Message: "installation task was created but saved settings could not be verified", Err: verifyErr}
		}
		state, history := manualInstallationExecutionHistory(stats)
		receipt = ManualInstallationReceipt{
			Ref:              ref,
			State:            state,
			Schedule:         "manual",
			StartRequested:   false,
			ExecutionHistory: history,
		}
		return nil
	})
	if err != nil {
		if !ref.IsZero() {
			return ManualInstallationReceipt{Ref: ref}, &Error{Code: ErrOutcomeUnknown, Outcome: OutcomeUnknown, Message: "installation task was created but saved settings could not be verified", Err: err}
		}
		return ManualInstallationReceipt{}, upstreamError("could not create manual installation task", err)
	}
	return receipt, nil
}

func (d *Deployments) verifyCreatedManualInstallation(ctx context.Context, b *kscapi.Budget, id string, input ManualInstallationInput, preview ManualInstallationPreview, packageID int64, targetHostNames []string) (kscapi.TaskStatistics, error) {
	groupID, err := d.client.Tasks().currentGroup(ctx, b, OpGetTaskDeployment, id)
	if err != nil {
		return kscapi.TaskStatistics{}, err
	}
	summary, err := d.client.native.GetTask(ctx, b, id)
	if err != nil {
		return kscapi.TaskStatistics{}, err
	}
	data, err := d.client.native.GetTaskData(ctx, b, id)
	if err != nil {
		return kscapi.TaskStatistics{}, err
	}
	event, err := d.client.native.GetTaskStartEvent(ctx, b, id)
	if err != nil {
		return kscapi.TaskStatistics{}, err
	}
	stats, err := d.client.native.GetTaskStatistics2(ctx, b, id)
	if err != nil {
		return kscapi.TaskStatistics{}, err
	}
	packageInfo, err := d.readPackage(ctx, b, packageID, input.PackageRef)
	if err != nil {
		return kscapi.TaskStatistics{}, err
	}
	if !manualInstallationMatchesSavedData(groupID, summary, data, event, stats, packageInfo, packageID, input, preview, targetHostNames) {
		return kscapi.TaskStatistics{}, apiError(ErrPreconditionFailed, "saved installation settings did not match the requested manual task", nil)
	}
	return stats, nil
}

func manualInstallationMatchesSavedData(groupID int64, summary kscapi.TaskSummary, data map[string]jsontext.Value, event kscapi.TaskStartEvent, stats kscapi.TaskStatistics, packageInfo DeploymentPackage, packageID int64, input ManualInstallationInput, preview ManualInstallationPreview, targetHostNames []string) bool {
	if groupID != -1 || summary.Name != "Remote Installation" || summary.DisplayName != input.Name ||
		summary.ProductName != preview.Package.Product || summary.Version != preview.Package.ProductVersion ||
		event.EventType != "PRTS_EVENT_NONE" || packageInfo.ETag == "" || packageInfo.ETag != preview.Package.ETag {
		return false
	}
	if !stats.HasCounter("Running") || stats.Running != 0 || !stats.HasCounter("Scheduled") || stats.Scheduled != 0 || !stats.HasCounter("Paused") || stats.Paused != 0 {
		return false
	}
	root := deploymentMap(data)
	scheduleType, scheduleOK := deploymentInt(root["TASKSCH_TYPE"])
	info := deploymentMap(root["TASK_INFO_PARAMS"])
	additional := deploymentMap(root["TASK_ADDITIONAL_PARAMS"])
	name, nameOK := deploymentString(info["DisplayName"])
	assignmentGroup, groupOK := deploymentInt(info["PRTS_TASK_GROUPID"])
	targetType, targetTypeOK := deploymentInt(info["PRTS_TASK_TARGET_COMPUTERS_TYPE"])
	subtype, subtypeOK := deploymentInt(info["klprts-TaskScheduleSubtype"])
	savedPackageID, packageIssue := deploymentSingleInstallPackage(additional)
	checkOS, checkOSOK := deploymentBool(additional["KLTSK_RI_CHECK_OS"])
	viaAgent, viaAgentOK := deploymentBool(additional["KLTSK_RI_USE_NAGENT"])
	viaShare, viaShareOK := deploymentBool(additional["KLTSK_RI_USE_SHARE"])
	viaShareServer, viaShareServerOK := deploymentBool(additional["KLTSK_RI_USE_SHARE_SRV"])
	viaShareUser, viaShareUserOK := deploymentBool(additional["KLTSK_RI_USE_SHARE_UA"])
	immediate, immediateOK := deploymentBool(additional["KLTSK_RU_REBOOT_IMMEDIATELY"])
	askUser, askUserOK := deploymentBool(additional["KLTSK_RU_REBOOT_ASK_FOR_REBOOT"])
	forceApps, forceAppsOK := deploymentBool(additional["KLTSK_RU_FORCE_APPS_CLOSED"])
	askPeriod, askPeriodOK := deploymentInt(additional["KLTSK_RU_REBOOT_ASK_FOR_REBOOT_PERIOD"])
	forcePeriod, forcePeriodOK := deploymentInt(additional["KLTSK_RU_REBOOT_FORCE_REBOOT_PERIOD"])
	if !scheduleOK || scheduleType != 0 || !nameOK || name != input.Name || !groupOK || assignmentGroup != -1 ||
		!targetTypeOK || targetType != 1 || !subtypeOK || subtype != 256 || packageIssue != "" || int64(savedPackageID) != packageID ||
		!checkOSOK || checkOS == nil || !*checkOS || !viaAgentOK || viaAgent == nil || !*viaAgent ||
		!viaShareOK || viaShare == nil || *viaShare || !viaShareServerOK || viaShareServer == nil || *viaShareServer ||
		!viaShareUserOK || viaShareUser == nil || *viaShareUser || !immediateOK || immediate == nil || *immediate ||
		!askUserOK || askUser == nil || *askUser || !forceAppsOK || forceApps == nil || *forceApps ||
		!askPeriodOK || askPeriod != 0 || !forcePeriodOK || forcePeriod != 0 {
		return false
	}
	configured, ok := parseConfiguredDeploymentHosts(info["HostList"])
	if !ok || len(configured) != len(input.TargetRefs) {
		return false
	}
	wanted := make(map[string]struct{}, len(targetHostNames))
	for _, host := range targetHostNames {
		wanted[host] = struct{}{}
	}
	for _, target := range configured {
		if target.HostName == "" || target.Preliminary == nil || *target.Preliminary {
			return false
		}
		if _, ok := wanted[target.HostName]; !ok {
			return false
		}
		delete(wanted, target.HostName)
	}
	return len(wanted) == 0
}

func validateDeploymentRunInput(input DeploymentRunInput) error {
	switch input.AssignmentMode {
	case "existing_assignment":
		if len(input.TargetRefs) != 0 {
			return apiError(ErrInvalidRequest, "target_refs are only accepted with exact_targets mode", nil)
		}
	case "exact_targets":
		if len(input.TargetRefs) == 0 || len(input.TargetRefs) > deploymentAssignmentTargetLimit {
			return apiError(ErrInvalidRequest, "exact_targets mode requires 1..100 target_refs", nil)
		}
		if err := validateUniqueDeviceRefs(input.TargetRefs); err != nil {
			return err
		}
	default:
		return apiError(ErrInvalidRequest, "assignment_mode must be existing_assignment or exact_targets", nil)
	}
	return nil
}

func validateManualInstallationInput(input ManualInstallationInput) error {
	if input.PackageRef.IsZero() || strings.TrimSpace(input.Name) == "" || len(input.Name) > 100 || strings.TrimSpace(input.Name) != input.Name {
		return apiError(ErrInvalidRequest, "package_ref and a task name of 1..100 trimmed characters are required", nil)
	}
	if len(input.TargetRefs) == 0 || len(input.TargetRefs) > deploymentAssignmentTargetLimit {
		return apiError(ErrInvalidRequest, "manual installation requires 1..100 target_refs", nil)
	}
	return validateUniqueDeviceRefs(input.TargetRefs)
}

func validateUniqueDeviceRefs(refs []DeviceRef) error {
	seen := make(map[string]struct{}, len(refs))
	for _, ref := range refs {
		if ref.IsZero() {
			return apiError(ErrInvalidRequest, "device references must not be empty", nil)
		}
		if _, ok := seen[ref.String()]; ok {
			return apiError(ErrInvalidRequest, "device references must be unique", nil)
		}
		seen[ref.String()] = struct{}{}
	}
	return nil
}

func (d *Deployments) readPackage(ctx context.Context, b *kscapi.Budget, id int64, ref ResourceRef) (DeploymentPackage, error) {
	if err := d.client.authorize(ctx, Intent{Operation: OpGetDeploymentPackage, Impact: ImpactRead, TargetGeneration: d.client.generation}); err != nil {
		return DeploymentPackage{}, err
	}
	raw, err := d.client.native.GetPackageInfo2(ctx, b, id)
	if err != nil {
		return DeploymentPackage{}, err
	}
	return parseDeploymentPackage(ref, raw), nil
}

func (d *Deployments) readTask(ctx context.Context, b *kscapi.Budget, tr *telemetry.Trace, id string, ref ResourceRef) (TaskDeployment, error) {
	c := d.client
	taskGroupID, err := c.Tasks().currentGroup(ctx, b, OpGetTaskDeployment, id)
	if err != nil {
		return TaskDeployment{}, err
	}
	task, err := c.native.GetTask(ctx, b, id)
	if err != nil {
		return TaskDeployment{}, err
	}
	data, err := c.native.GetTaskData(ctx, b, id)
	if err != nil {
		return TaskDeployment{}, err
	}
	values := deploymentMap(data)
	info := deploymentMap(values["TASK_INFO_PARAMS"])
	additional := deploymentMap(values["TASK_ADDITIONAL_PARAMS"])
	dataGroupID, hasDataGroupID := deploymentInt(info["PRTS_TASK_GROUPID"])
	if hasDataGroupID && int64(dataGroupID) != taskGroupID {
		return TaskDeployment{}, &Error{Code: ErrPreconditionFailed, Message: "task group assignment changed while it was read"}
	}
	view := TaskDeployment{
		Ref:               ref,
		Name:              task.DisplayName,
		Type:              task.Name,
		Product:           task.ProductName,
		ProductVersion:    task.Version,
		Effect:            "unknown",
		Assignment:        DeploymentAssignment{Kind: "unknown", Coverage: "unknown"},
		Schedule:          DeploymentSchedule{Mode: "unknown", EventMode: "unknown"},
		Reboot:            deploymentReboot(additional),
		configFingerprint: deploymentETag(data),
	}
	startEvent, eventErr := c.native.GetTaskStartEvent(ctx, b, id)
	eventType := ""
	if eventErr == nil {
		eventType = startEvent.EventType
	} else {
		view.Schedule.EventMode = "unavailable"
	}
	view.Schedule = taskSchedule(info, values["TASKSCH_TYPE"], eventType)
	if eventErr != nil {
		view.Schedule.EventMode = "unavailable"
	}
	stats, statsErr := c.native.GetTaskStatistics2(ctx, b, id)
	if statsErr != nil {
		stats, statsErr = c.native.GetTaskStatistics(ctx, b, id)
	}
	view.Status = deploymentTaskStatus(stats, statsErr == nil)

	switch task.Name {
	case "Remote Installation", "KLNAG_TASK_REMOTE_INSTALL":
		checkPlatform, checkPlatformOK := deploymentBool(additional["KLTSK_RI_CHECK_OS"])
		viaAgent, viaAgentOK := deploymentBool(additional["KLTSK_RI_USE_NAGENT"])
		viaShare, viaShareOK := deploymentBool(additional["KLTSK_RI_USE_SHARE"])
		install := &DeploymentInstallSettings{CheckPlatform: checkPlatform, ViaAgent: viaAgent, ViaShare: viaShare, DeliveryMode: "unknown"}
		view.Installation = install
		if !checkPlatformOK || !viaAgentOK || !viaShareOK {
			view.BlockingIssue = "installation_settings_incomplete"
		} else if !*checkPlatform {
			view.BlockingIssue = "package_platform_check_disabled"
		} else if *viaAgent == *viaShare {
			view.BlockingIssue = "installation_delivery_mode_ambiguous"
		} else if *viaAgent {
			install.DeliveryMode = "agent"
		} else {
			install.DeliveryMode = "share"
		}
		packageID, packageIssue := deploymentSingleInstallPackage(additional)
		if packageIssue == "" {
			packageRef, refErr := c.EncodeIntResourceRef(RefKindPackage, packageID)
			if refErr != nil {
				return TaskDeployment{}, refErr
			}
			if err := c.authorize(ctx, Intent{Operation: OpGetDeploymentPackage, Impact: ImpactRead, TargetGeneration: c.generation}); err != nil {
				return TaskDeployment{}, err
			}
			packageRaw, readErr := c.native.GetPackageInfo2(ctx, b, int64(packageID))
			if readErr != nil {
				return TaskDeployment{}, readErr
			}
			view.Package = deploymentPointer(parseDeploymentPackage(packageRef, packageRaw))
			view.Effect = "installation"
		} else {
			view.BlockingIssue = packageIssue
		}
	case "Remote Deinstallation", "KLNAG_TASK_REMOTE_UNINSTALL":
		product, _ := deploymentString(additional["ProductName"])
		version, _ := deploymentString(additional["ProductVersion"])
		uninstallType, hasType := deploymentInt(additional["UninstallType"])
		if product != "" && product != "AllControlledProducts" && version != "" && hasType && (uninstallType == 0 || uninstallType == 2) {
			custom, hasCustom := deploymentBool(additional["IsInvUserDefinedUninstall"])
			if hasCustom && custom != nil && !*custom {
				view.Effect = "software_removal"
				view.RemovalProduct = product
				view.RemovalVersion = version
				view.RemovalType = new(uninstallType)
			} else {
				view.BlockingIssue = "custom_or_unverified_removal_unsupported"
			}
		} else {
			view.BlockingIssue = "removal_target_unverified"
		}
	}
	assignment, assignmentErr := d.readAssignment(ctx, b, tr, info)
	if assignmentErr != nil {
		return TaskDeployment{}, assignmentErr
	}
	view.Assignment = assignment
	if assignment.Kind == "group" && (!hasDataGroupID || taskGroupID < 0 || int64(assignment.taskGroupID) != taskGroupID) {
		return TaskDeployment{}, &Error{Code: ErrPreconditionFailed, Message: "task group assignment changed while it was read"}
	}
	if taskGroupID >= 0 && !view.Assignment.rootIDs.valid() {
		roots, rootsErr := c.readGroupRootIDs(ctx, b, tr.ID, "", nil)
		if rootsErr != nil {
			return TaskDeployment{}, rootsErr
		}
		view.Assignment.rootIDs = roots
	}
	view.Assignment.taskGroupID = taskGroupID
	view.Assignment.hasTaskGroup = true
	view.ETag = deploymentTaskETag(view)
	if view.ETag == "" {
		return TaskDeployment{}, apiError(ErrInternalError, "could not fingerprint task deployment", nil)
	}
	return view, nil
}

func deploymentSingleInstallPackage(additional map[string]any) (int, string) {
	if rawExtra, present := additional["KLTSKDPL_PACKAGE_NAGENT"]; present {
		extra := deploymentUnwrap(rawExtra)
		if !deploymentIsNil(extra) {
			extraPackage, ok := deploymentInt(extra)
			if !ok || extraPackage != 0 {
				return 0, "multiple_install_packages_unsupported"
			}
		}
	}
	packageID, hasPackage := deploymentInt(additional["KLTSKDPL_PACKAGE_PRODUCT"])
	if !hasPackage || packageID <= 0 {
		return 0, "installation_package_unavailable"
	}
	return packageID, ""
}

func deploymentIsNil(value any) bool {
	if value == nil {
		return true
	}
	if raw, ok := value.(jsontext.Value); ok {
		return strings.TrimSpace(string(raw)) == "null"
	}
	return false
}

func deploymentReboot(additional map[string]any) DeploymentReboot {
	immediate, immediateOK := deploymentBool(additional["KLTSK_RU_REBOOT_IMMEDIATELY"])
	askUser, askUserOK := deploymentBool(additional["KLTSK_RU_REBOOT_ASK_FOR_REBOOT"])
	askPeriod, askPeriodOK := deploymentInt(additional["KLTSK_RU_REBOOT_ASK_FOR_REBOOT_PERIOD"])
	forcePeriod, forcePeriodOK := deploymentInt(additional["KLTSK_RU_REBOOT_FORCE_REBOOT_PERIOD"])
	forceApps, forceAppsOK := deploymentBool(additional["KLTSK_RU_FORCE_APPS_CLOSED"])
	result := DeploymentReboot{
		TaskPolicy: "unknown", Immediate: immediate, AskUser: askUser,
		AskPeriodSeconds: optionalIntPointer(askPeriod, askPeriodOK), ForcePeriodSeconds: optionalIntPointer(forcePeriod, forcePeriodOK),
		ForceApplicationsClosed: forceApps, InstallerMayRequestRestart: true,
	}
	if immediateOK && *immediate || askUserOK && *askUser {
		if immediateOK && *immediate {
			result.TaskPolicy = "immediate"
		} else {
			result.TaskPolicy = "prompt"
		}
	} else if forcePeriodOK && forcePeriod > 0 {
		result.TaskPolicy = "forced"
	} else if immediateOK && askUserOK && !*immediate && !*askUser && askPeriodOK && forcePeriodOK && forceAppsOK && forceApps != nil && !*forceApps {
		result.TaskPolicy = "none"
	}
	return result
}

func (d *Deployments) readAssignment(ctx context.Context, b *kscapi.Budget, tr *telemetry.Trace, info map[string]any) (DeploymentAssignment, error) {
	groupID, hasGroupID := deploymentInt(info["PRTS_TASK_GROUPID"])
	selectionID, hasSelection := deploymentInt(info[".HstQueryId"])
	hostListValue, hasHostList := info["HostList"]
	excludedIDs, excludedOK := deploymentIntList(info["PRTS_EXCEPT_GROUPIDS"])
	if !excludedOK {
		return DeploymentAssignment{Kind: "unknown", Coverage: "unknown", Issue: "assignment_data_unreadable"}, nil
	}
	if hasGroupID && groupID >= 0 {
		if hasHostList || hasSelection && selectionID > 0 {
			return DeploymentAssignment{Kind: "unknown", Coverage: "unknown", Issue: "conflicting_assignment_fields"}, nil
		}
		roots, err := d.client.readGroupRootIDs(ctx, b, tr.ID, "", nil)
		if err != nil {
			return DeploymentAssignment{}, err
		}
		ref, err := groupRecordRefWithRoots(d.client.key, d.client.generation, groupID, roots)
		if err != nil {
			return DeploymentAssignment{}, err
		}
		prohibited := false
		if raw, ok := info["PRTS_TASK_PROHIBITED_FOR_SUBGROUPS"]; ok {
			value, valid := deploymentBool(raw)
			if !valid || value == nil {
				return DeploymentAssignment{Kind: "unknown", Coverage: "unknown", Issue: "inheritance_unreadable"}, nil
			}
			prohibited = *value
		}
		includes := !prohibited
		assignment := DeploymentAssignment{
			Kind: "group", GroupRef: &ref, IncludesSubgroups: &includes,
			Coverage: "unknown", IdentityVerified: true, rootIDs: roots, taskGroupID: int64(groupID), hasTaskGroup: true,
		}
		for _, excludedID := range excludedIDs {
			excludedRef, refErr := groupRecordRefWithRoots(d.client.key, d.client.generation, excludedID, roots)
			if refErr != nil {
				return DeploymentAssignment{}, refErr
			}
			assignment.ExcludedGroupRefs = append(assignment.ExcludedGroupRefs, excludedRef)
		}
		if err := d.client.authorize(ctx, Intent{Operation: OpSearchDevices, Impact: ImpactRead, TargetGeneration: d.client.generation, RequestedGroup: &ref, ResolvedGroupID: &groupID, Fields: []DeviceField{DisplayName}}); err != nil {
			assignment.IdentityVerified = false
			assignment.Issue = "group_assignment_unavailable"
			return assignment, nil
		}
		branch, branchErr := d.client.native.SearchBranch(ctx, b, groupID, includes)
		if branchErr != nil {
			assignment.IdentityVerified = false
			assignment.Issue = "group_membership_unavailable"
			return assignment, nil
		}
		for _, currentID := range branch.IDs[1:] {
			if err := d.client.authorize(ctx, Intent{
				Operation: OpSearchDevices, Impact: ImpactRead, TargetGeneration: d.client.generation,
				RequestedGroup: &ref, ResolvedGroupID: &currentID, Fields: []DeviceField{DisplayName},
			}); err != nil {
				assignment.IdentityVerified = false
				assignment.Issue = "group_assignment_unavailable"
				return assignment, nil
			}
		}
		for _, excludedID := range excludedIDs {
			if err := d.client.authorize(ctx, Intent{
				Operation: OpSearchDevices, Impact: ImpactRead, TargetGeneration: d.client.generation,
				RequestedGroup: &ref, ResolvedGroupID: &excludedID, Fields: []DeviceField{DisplayName},
			}); err != nil {
				assignment.IdentityVerified = false
				assignment.Issue = "group_assignment_unavailable"
				return assignment, nil
			}
		}
		assignment.includedGroupIDs = slices.Clone(branch.IDs)
		assignment.excludedGroupIDs = slices.Clone(excludedIDs)
		definition := make([]string, 0, len(branch.IDs)+len(excludedIDs))
		for _, currentID := range branch.IDs {
			currentRef, refErr := groupRecordRefWithRoots(d.client.key, d.client.generation, currentID, roots)
			if refErr != nil {
				return DeploymentAssignment{}, refErr
			}
			definition = append(definition, "include:"+currentRef.String())
		}
		for _, excludedID := range excludedIDs {
			currentRef, refErr := groupRecordRefWithRoots(d.client.key, d.client.generation, excludedID, roots)
			if refErr != nil {
				return DeploymentAssignment{}, refErr
			}
			definition = append(definition, "exclude:"+currentRef.String())
		}
		slices.Sort(definition)
		assignment.DefinitionETag = deploymentETag(definition)
		if len(excludedIDs) == 0 {
			window, countErr := d.client.native.SearchHosts(ctx, b, tr.ID, deploymentGroupCountRequest(groupID, branch.IDs[1:]))
			if countErr == nil && window.CleanupErr == nil {
				applyDeploymentGroupCount(&assignment, window.Count)
			} else {
				assignment.Issue = "group_count_unavailable"
			}
		} else {
			assignment.Issue = "excluded_group_membership_not_counted"
		}
		return assignment, nil
	}
	if hasSelection && selectionID > 0 {
		ref, err := d.client.EncodeIntResourceRef(RefKindQuery, selectionID)
		if err != nil {
			return DeploymentAssignment{}, err
		}
		return DeploymentAssignment{Kind: "selection", SelectionRef: &ref, Coverage: "unknown", Issue: "selection_membership_not_established"}, nil
	}
	if hasHostList {
		roots, err := d.client.readGroupRootIDs(ctx, b, tr.ID, "", nil)
		if err != nil {
			return DeploymentAssignment{}, err
		}
		return d.readFixedAssignment(ctx, b, tr, hostListValue, roots)
	}
	if hasGroupID {
		return DeploymentAssignment{Kind: "unknown", Coverage: "unknown", Issue: "assignment_group_unavailable"}, nil
	}
	return DeploymentAssignment{Kind: "unknown", Coverage: "unknown", Issue: "assignment_not_present"}, nil
}

func deploymentGroupCountRequest(groupID int, descendants []int) kscapi.FindHostsRequest {
	return kscapi.FindHostsRequest{
		GroupID: groupID, Descendants: slices.Clone(descendants), CountOnly: true,
		Fields: []string{kscapi.AttrHostName}, RowsLimit: kscapi.MaxHostWindow + 1, AccessorLifetimeSec: 60,
	}
}

func applyDeploymentGroupCount(assignment *DeploymentAssignment, count int) {
	if assignment == nil || count < 0 {
		return
	}
	if count > kscapi.MaxHostWindow {
		assignment.Coverage = "truncated"
		assignment.Issue = "group_count_exceeds_supported_window"
		return
	}
	assignment.VisibleDeviceCount = deploymentPointer(count)
	assignment.Coverage = "current_account"
}

func deploymentIntList(value any) ([]int, bool) {
	if value == nil {
		return []int{}, true
	}
	items := deploymentArray(value)
	if items == nil {
		return nil, false
	}
	out := make([]int, 0, len(items))
	seen := make(map[int]struct{}, len(items))
	for _, item := range items {
		id, ok := deploymentInt(item)
		if !ok || id < 0 {
			return nil, false
		}
		if _, exists := seen[id]; exists {
			return nil, false
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	return out, true
}

type configuredDeploymentHost struct {
	HostName    string
	DisplayName string
	Preliminary *bool
}

func parseConfiguredDeploymentHosts(value any) ([]configuredDeploymentHost, bool) {
	items := deploymentArray(value)
	if items == nil {
		return nil, false
	}
	result := make([]configuredDeploymentHost, 0, len(items))
	seen := make(map[string]struct{}, len(items))
	for _, item := range items {
		fields := deploymentMap(item)
		host, _ := deploymentString(fields["HostName"])
		display, _ := deploymentString(fields["HostDispName"])
		preliminary, hasPreliminary := deploymentBool(fields["Preliminary"])
		if host == "" && display == "" || hasPreliminary && preliminary == nil {
			return nil, false
		}
		identity := host
		if identity == "" {
			identity = "display:" + display
		}
		if _, ok := seen[identity]; ok {
			return nil, false
		}
		seen[identity] = struct{}{}
		result = append(result, configuredDeploymentHost{HostName: host, DisplayName: display, Preliminary: preliminary})
	}
	return result, len(result) > 0
}

func (d *Deployments) readFixedAssignment(ctx context.Context, b *kscapi.Budget, tr *telemetry.Trace, raw any, roots groupRootIDs) (DeploymentAssignment, error) {
	configured, ok := parseConfiguredDeploymentHosts(raw)
	if !ok {
		return DeploymentAssignment{Kind: "unknown", Coverage: "unknown", Issue: "fixed_assignment_unreadable", rootIDs: roots}, nil
	}
	assignment := DeploymentAssignment{Kind: "fixed_devices", ConfiguredCount: deploymentPointer(len(configured)), Coverage: "unknown", rootIDs: roots}
	ids := make([]string, 0, len(configured))
	for _, item := range configured {
		if item.HostName == "" {
			assignment.Issue = "display_name_target_is_ambiguous"
			return assignment, nil
		}
		ids = append(ids, item.HostName)
	}
	if len(ids) == 0 {
		return assignment, nil
	}
	chunks := (len(configured) + deploymentAssignmentTargetLimit - 1) / deploymentAssignmentTargetLimit
	if !b.ReserveForChunkedReads(chunks) {
		assignment.Issue = "fixed_target_identity_unavailable"
		return assignment, nil
	}
	allTargets := make([]DeploymentTaskTarget, 0, len(configured))
	allRefs := make([]DeviceRef, 0, len(configured))
	for start := 0; start < len(configured); start += deploymentAssignmentTargetLimit {
		end := min(start+deploymentAssignmentTargetLimit, len(configured))
		chunkIDs := ids[start:end]
		rows, err := d.client.native.TargetRecords(ctx, b, tr.ID, chunkIDs, []string{
			kscapi.AttrDisplayName, kscapi.AttrOperatingSystem, kscapi.AttrPlatformType, kscapi.AttrHostFlags,
		})
		if err != nil {
			assignment.Issue = "fixed_target_identity_unavailable"
			return assignment, nil
		}
		refs := make([]DeviceRef, 0, len(chunkIDs))
		for _, hostName := range chunkIDs {
			row, exists := rows[hostName]
			if !exists || row.InstanceID == nil || *row.InstanceID == "" {
				assignment.Issue = "fixed_target_identity_unavailable"
				return assignment, nil
			}
			ref, refErr := encodeDeviceRef(d.client.key, d.client.generation, hostName, *row.InstanceID)
			if refErr != nil {
				return DeploymentAssignment{}, refErr
			}
			refs = append(refs, ref)
		}
		for i, ref := range refs {
			configuredRow := rows[ids[start+i]]
			if configuredRow.InstanceID == nil || configuredRow.GroupID == nil {
				assignment.Issue = "fixed_target_identity_unavailable"
				return assignment, nil
			}
			if authErr := d.authorizeDeploymentTargetRead(ctx, ref, nil); authErr != nil {
				assignment.Issue = "fixed_target_identity_unavailable"
				return assignment, nil
			}
			if authErr := d.authorizeDeploymentTargetRead(ctx, ref, configuredRow.GroupID); authErr != nil {
				assignment.Issue = "fixed_target_identity_unavailable"
				return assignment, nil
			}
			configuredHost := configured[start+i]
			target, targetErr := deploymentTargetFromHostRow(d.client, ref, rows[ids[start+i]], roots)
			if targetErr != nil || target.groupID == nil {
				assignment.Issue = "fixed_target_identity_unavailable"
				return assignment, nil
			}
			assignment.targetGroupIDs = append(assignment.targetGroupIDs, *target.groupID)
			allTargets = append(allTargets, DeploymentTaskTarget{DeploymentTarget: target, Preliminary: configuredHost.Preliminary})
			allRefs = append(allRefs, ref)
			if target.PlatformCode == nil {
				assignment.targetPlatformCodes = append(assignment.targetPlatformCodes, -1)
			} else {
				assignment.targetPlatformCodes = append(assignment.targetPlatformCodes, *target.PlatformCode)
			}
		}
	}
	assignment.VerifiedCount = deploymentPointer(len(allRefs))
	assignment.Coverage = "exact"
	assignment.IdentityVerified = true
	assignment.targetSet = slices.Clone(allRefs)
	assignment.DefinitionETag = deploymentETag(refStrings(allRefs))
	if len(allTargets) > deploymentAssignmentTargetLimit {
		assignment.Targets = slices.Clone(allTargets[:deploymentAssignmentTargetLimit])
		assignment.TargetsTruncated = true
	} else {
		assignment.Targets = allTargets
	}
	return assignment, nil
}

func refStrings(refs []DeviceRef) []string {
	out := make([]string, 0, len(refs))
	for _, ref := range refs {
		out = append(out, ref.String())
	}
	slices.Sort(out)
	return out
}

func deploymentTargetObservationMatches(first, second kscapi.HostRow) bool {
	return first.HostName != "" && first.HostName == second.HostName &&
		first.InstanceID != nil && second.InstanceID != nil && *first.InstanceID == *second.InstanceID &&
		first.GroupID != nil && second.GroupID != nil && *first.GroupID == *second.GroupID &&
		first.VServerID != nil && second.VServerID != nil && *first.VServerID == 0 && *second.VServerID == 0
}

func deploymentTargetFromHostRow(c *Client, ref DeviceRef, row kscapi.HostRow, roots groupRootIDs) (DeploymentTarget, error) {
	result := DeploymentTarget{Ref: ref}
	if row.DisplayName != nil {
		result.Name = *row.DisplayName
	}
	if row.OS != nil {
		result.OperatingSystem = *row.OS
	}
	if row.PlatformType != nil {
		result.Platform = deploymentPlatform(*row.PlatformType, true)
		result.PlatformCode = deploymentPointer(*row.PlatformType)
	} else {
		result.Platform = "unknown"
	}
	if row.Flags != nil {
		result.AgentInstalled = deploymentPointer(*row.Flags&4 != 0)
	}
	if row.GroupID != nil {
		group, err := groupRecordRefWithRoots(c.key, c.generation, *row.GroupID, roots)
		if err != nil {
			return DeploymentTarget{}, err
		}
		result.GroupRef = &group
		result.groupID = deploymentPointer(*row.GroupID)
	} else {
		return DeploymentTarget{}, kscapi.ErrMalformedResponse
	}
	return result, nil
}

func (d *Deployments) inspectTargets(ctx context.Context, b *kscapi.Budget, tr *telemetry.Trace, refs []DeviceRef) ([]DeploymentTarget, error) {
	return d.inspectTargetsWithRoots(ctx, b, tr, refs, groupRootIDs{})
}

func (d *Deployments) inspectTargetsWithRoots(ctx context.Context, b *kscapi.Budget, tr *telemetry.Trace, refs []DeviceRef, roots groupRootIDs) ([]DeploymentTarget, error) {
	if len(refs) == 0 || len(refs) > deploymentAssignmentTargetLimit {
		return nil, apiError(ErrInvalidRequest, "expected 1..100 device references", nil)
	}
	if err := validateUniqueDeviceRefs(refs); err != nil {
		return nil, err
	}
	hostNames := make([]string, 0, len(refs))
	instances := make([]string, 0, len(refs))
	for _, ref := range refs {
		host, instance, decodeErr := decodeDeviceRef(d.client.key, d.client.generation, ref)
		if decodeErr != nil {
			return nil, invalidReference()
		}
		if err := d.authorizeDeploymentTargetRead(ctx, ref, nil); err != nil {
			return nil, err
		}
		hostNames = append(hostNames, host)
		instances = append(instances, instance)
	}
	rows, err := d.client.native.TargetRecords(ctx, b, tr.ID, hostNames, []string{
		kscapi.AttrDisplayName, kscapi.AttrOperatingSystem, kscapi.AttrPlatformType, kscapi.AttrHostFlags,
	})
	if err != nil {
		return nil, err
	}
	for i, ref := range refs {
		row, ok := rows[hostNames[i]]
		if !ok || row.InstanceID == nil || *row.InstanceID != instances[i] || row.GroupID == nil || *row.GroupID < 0 {
			return nil, &Error{Code: ErrPreconditionFailed, Message: "device identity changed since it was selected"}
		}
		if err := d.authorizeDeploymentTargetRead(ctx, ref, row.GroupID); err != nil {
			return nil, err
		}
	}
	if !roots.valid() {
		roots, err = d.client.readGroupRootIDs(ctx, b, tr.ID, "", nil)
		if err != nil {
			return nil, err
		}
	}
	result := make([]DeploymentTarget, 0, len(refs))
	for i, ref := range refs {
		row, ok := rows[hostNames[i]]
		if !ok || row.InstanceID == nil || *row.InstanceID != instances[i] {
			return nil, &Error{Code: ErrPreconditionFailed, Message: "device identity changed since it was selected"}
		}
		target, targetErr := deploymentTargetFromHostRow(d.client, ref, row, roots)
		if targetErr != nil {
			return nil, targetErr
		}
		result = append(result, target)
	}
	return result, nil
}

func (d *Deployments) authorizeDeploymentTargetRead(ctx context.Context, ref DeviceRef, groupID *int) error {
	return d.client.authorize(ctx, Intent{
		Operation: OpGetDevice, Impact: ImpactRead, TargetGeneration: d.client.generation,
		RequestedDevice: &ref, Fields: []DeviceField{DisplayName, DeviceGroupField, OperatingSystem, Connection},
		ResolvedGroupID: groupID,
	})
}

func (d *Deployments) previewTaskRunInScope(ctx context.Context, b *kscapi.Budget, tr *telemetry.Trace, task TaskDeployment, input DeploymentRunInput) (DeploymentRunPreview, error) {
	preview := DeploymentRunPreview{Task: task, AssignmentMode: input.AssignmentMode}
	if task.Effect != "installation" && task.Effect != "software_removal" {
		preview.BlockingReason = "task_effect_unknown_or_mixed"
		return d.finishRunPreview(preview, input), nil
	}
	if task.BlockingIssue != "" {
		preview.BlockingReason = task.BlockingIssue
		return d.finishRunPreview(preview, input), nil
	}
	if task.Effect == "installation" && task.Package == nil {
		preview.BlockingReason = "installation_package_unavailable"
		return d.finishRunPreview(preview, input), nil
	}
	if task.Status.Running == nil || task.Status.Paused == nil {
		preview.BlockingReason = "task_status_unavailable"
		return d.finishRunPreview(preview, input), nil
	}
	if *task.Status.Running > 0 || *task.Status.Paused > 0 {
		preview.BlockingReason = "task_has_active_or_paused_instances"
		return d.finishRunPreview(preview, input), nil
	}
	assignment := task.Assignment
	if input.AssignmentMode == "existing_assignment" {
		if assignment.Kind != "group" && assignment.Kind != "fixed_devices" || !assignment.IdentityVerified {
			preview.BlockingReason = "assignment_not_verifiable"
			return d.finishRunPreview(preview, input), nil
		}
		if task.Effect == "installation" && assignment.Kind == "fixed_devices" && !targetPlatformCodesMatch(task.Package.PlatformCode, assignment.targetPlatformCodes) {
			preview.BlockingReason = "package_platform_is_incompatible_or_unknown"
			return d.finishRunPreview(preview, input), nil
		}
		if assignment.Kind == "fixed_devices" {
			preview.SelectedCount = len(assignment.targetSet)
		}
		preview.CanRun = true
		if assignment.Kind == "group" && assignment.Coverage != "exact" {
			preview.Warnings = append(preview.Warnings, "the confirmed group rule can include devices outside the current account visibility")
		}
		if task.Effect == "installation" && assignment.Kind == "group" {
			preview.Warnings = append(preview.Warnings, "group members are dynamic; package compatibility is not verified for every member")
		}
		if task.Reboot.TaskPolicy == "unknown" {
			preview.Warnings = append(preview.Warnings, "task restart settings are incomplete; installer behavior can still request a restart")
		} else if task.Reboot.InstallerMayRequestRestart {
			preview.Warnings = append(preview.Warnings, "task restart flags do not determine restart behavior inside the installer")
		}
		return d.finishRunPreview(preview, input), nil
	}

	if assignment.Kind == "group" {
		preview.BlockingReason = "dynamic_group_task_cannot_be_limited_to_exact_targets"
		return d.finishRunPreview(preview, input), nil
	}
	if assignment.Kind != "fixed_devices" || !assignment.IdentityVerified {
		preview.BlockingReason = "assignment_not_verifiable"
		return d.finishRunPreview(preview, input), nil
	}
	preview.SelectedCount = len(input.TargetRefs)
	comparison := compareResourceTargetRefs(refStrings(input.TargetRefs), refStrings(assignment.targetSet))
	preview.AdditionalCount = deploymentPointer(comparison.Additional)
	preview.MissingCount = deploymentPointer(comparison.Missing)
	if !comparison.Valid || !comparison.Equal || assignment.TargetsTruncated || len(assignment.Targets) != len(input.TargetRefs) {
		preview.BlockingReason = "fixed_assignment_does_not_match_selected_targets"
		return d.finishRunPreview(preview, input), nil
	}
	selected := make([]DeploymentTarget, 0, len(assignment.Targets))
	byRef := make(map[string]DeploymentTarget, len(assignment.Targets))
	for _, target := range assignment.Targets {
		byRef[target.Ref.String()] = target.DeploymentTarget
	}
	for _, ref := range input.TargetRefs {
		target, ok := byRef[ref.String()]
		if !ok {
			preview.BlockingReason = "assignment_not_verifiable"
			return d.finishRunPreview(preview, input), nil
		}
		selected = append(selected, target)
	}
	if task.Effect == "installation" && !targetsMatchPlatform(task.Package.PlatformCode, selected) {
		preview.BlockingReason = "package_platform_is_incompatible_or_unknown"
		return d.finishRunPreview(preview, input), nil
	}
	preview.CanRun = true
	return d.finishRunPreview(preview, input), nil
}

func compareResourceTargetRefs(selected, assigned []string) exactTargetComparison {
	selectedSet := make(map[string]struct{}, len(selected))
	assignedSet := make(map[string]struct{}, len(assigned))
	for _, value := range selected {
		if value == "" {
			return exactTargetComparison{}
		}
		if _, ok := selectedSet[value]; ok {
			return exactTargetComparison{}
		}
		selectedSet[value] = struct{}{}
	}
	for _, value := range assigned {
		if value == "" {
			return exactTargetComparison{}
		}
		if _, ok := assignedSet[value]; ok {
			return exactTargetComparison{}
		}
		assignedSet[value] = struct{}{}
	}
	if len(selectedSet) == 0 || len(assignedSet) == 0 {
		return exactTargetComparison{}
	}
	result := exactTargetComparison{Valid: true, Equal: true}
	for value := range assignedSet {
		if _, ok := selectedSet[value]; !ok {
			result.Additional++
			result.Equal = false
		}
	}
	for value := range selectedSet {
		if _, ok := assignedSet[value]; !ok {
			result.Missing++
			result.Equal = false
		}
	}
	return result
}

type exactTargetComparison struct {
	Valid      bool
	Equal      bool
	Additional int
	Missing    int
}

func (d *Deployments) finishRunPreview(preview DeploymentRunPreview, input DeploymentRunInput) DeploymentRunPreview {
	preview.ETag = deploymentETag(struct {
		TaskETag string   `json:"task_etag"`
		Mode     string   `json:"mode"`
		Targets  []string `json:"targets"`
	}{TaskETag: preview.Task.ETag, Mode: input.AssignmentMode, Targets: refStrings(input.TargetRefs)})
	return preview
}

func (d *Deployments) previewManualInstallationInScope(ctx context.Context, b *kscapi.Budget, tr *telemetry.Trace, input ManualInstallationInput) (ManualInstallationPreview, error) {
	packageID, ok := d.client.VerifyIntResourceRef(input.PackageRef.String(), RefKindPackage)
	if !ok {
		return ManualInstallationPreview{}, invalidReference()
	}
	packageInfo, err := d.readPackage(ctx, b, int64(packageID), input.PackageRef)
	if err != nil {
		return ManualInstallationPreview{}, err
	}
	targets, err := d.inspectTargets(ctx, b, tr, input.TargetRefs)
	if err != nil {
		return ManualInstallationPreview{}, err
	}
	preview := ManualInstallationPreview{
		Package:  packageInfo,
		Name:     input.Name,
		Schedule: DeploymentSchedule{Mode: "manual", EventMode: "none"},
		Reboot: DeploymentReboot{
			TaskPolicy: "none", Immediate: deploymentPointer(false), AskUser: deploymentPointer(false),
			AskPeriodSeconds: deploymentPointer(0), ForcePeriodSeconds: deploymentPointer(0),
			ForceApplicationsClosed: deploymentPointer(false), InstallerMayRequestRestart: true,
		},
		Targets: targets,
	}
	if packageInfo.Platform == "unknown" || packageInfo.Product == "" || packageInfo.ProductVersion == "" {
		preview.BlockingReason = "package_platform_or_product_identity_unknown"
	} else if !targetsMatchPlatform(packageInfo.PlatformCode, targets) {
		preview.BlockingReason = "package_platform_is_incompatible_or_unknown"
	} else {
		for _, target := range targets {
			if target.AgentInstalled == nil || !*target.AgentInstalled {
				preview.BlockingReason = "network_agent_not_confirmed_on_every_target"
				break
			}
		}
	}
	if preview.BlockingReason == "" && b.RemainingOrdinaryRPCs() < manualInstallationCommitAndVerifyRPCs {
		preview.BlockingReason = "insufficient_rpc_budget"
	}
	preview.CanCreate = preview.BlockingReason == ""
	preview.ETag = deploymentETag(struct {
		PackageETag string             `json:"package_etag"`
		Name        string             `json:"name"`
		Targets     []DeploymentTarget `json:"targets"`
		Schedule    DeploymentSchedule `json:"schedule"`
		Reboot      DeploymentReboot   `json:"reboot"`
	}{PackageETag: packageInfo.ETag, Name: input.Name, Targets: targets, Schedule: preview.Schedule, Reboot: preview.Reboot})
	return preview, nil
}

func targetsMatchPlatform(packagePlatformCode *int, targets []DeploymentTarget) bool {
	if len(targets) == 0 || packagePlatformCode == nil || !supportedDeploymentPlatform(*packagePlatformCode) {
		return false
	}
	for _, target := range targets {
		if target.PlatformCode == nil || *target.PlatformCode != *packagePlatformCode {
			return false
		}
	}
	return true
}

func targetPlatformCodesMatch(packagePlatformCode *int, platforms []int) bool {
	if len(platforms) == 0 || packagePlatformCode == nil || !supportedDeploymentPlatform(*packagePlatformCode) {
		return false
	}
	for _, platform := range platforms {
		if platform < 0 || platform != *packagePlatformCode {
			return false
		}
	}
	return true
}

func supportedDeploymentPlatform(code int) bool {
	switch code {
	case 0, 2, 6, 7, 10, 12, 13:
		return true
	default:
		return false
	}
}
