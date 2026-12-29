package kscapiadapter

import (
	"context"
	jsontext "encoding/json/jsontext"
	kscapi "github.com/like-a-freedom/ksc-api-adapter/internal/kscapi"
	telemetry "github.com/like-a-freedom/ksc-api-adapter/internal/telemetry"
)

func (d *Delivery) ListPackages(ctx context.Context) ([]map[string]any, error) {
	var out []map[string]jsontext.Value
	err := d.client.runExtOp(ctx, OpListPackages, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		out, rerr = d.client.native.ListPackages(ctx, b)
		return rerr
	})
	if err != nil {
		return nil, upstreamError("could not list packages", err)
	}
	return decodeRawSlice(out)
}

func (d *Delivery) ListPackages2(ctx context.Context) ([]map[string]any, error) {
	var out []map[string]jsontext.Value
	err := d.client.runExtOp(ctx, OpListPackages2, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		out, rerr = d.client.native.ListPackages2(ctx, b)
		return rerr
	})
	if err != nil {
		return nil, upstreamError("could not list packages v2", err)
	}
	return decodeRawSlice(out)
}

func (d *Delivery) GetPackageInfo(ctx context.Context, id int64) (map[string]any, error) {
	var out map[string]jsontext.Value
	err := d.client.runExtOp(ctx, OpGetPackageInfo, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		out, rerr = d.client.native.GetPackageInfo(ctx, b, id)
		return rerr
	})
	if err != nil {
		return nil, upstreamError("could not get package info", err)
	}
	return decodeRawMap(out)
}

func (d *Delivery) ListExecutablePackages(ctx context.Context) (map[string]any, error) {
	var out map[string]jsontext.Value
	err := d.client.runExtOp(ctx, OpListExecutablePackages, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		out, rerr = d.client.native.ListExecutablePackages(ctx, b)
		return rerr
	})
	if err != nil {
		return nil, upstreamError("could not list executable packages", err)
	}
	return decodeRawMap(out)
}

func (d *Delivery) GetPackageInfo2(ctx context.Context, id int64) (map[string]any, error) {
	var out map[string]jsontext.Value
	err := d.client.runExtOp(ctx, OpPackagesGetPackageInfo2, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		out, rerr = d.client.native.GetPackageInfo2(ctx, b, id)
		return rerr
	})
	if err != nil {
		return nil, upstreamError("could not get package info", err)
	}
	return decodeRawMap(out)
}

func (d *Delivery) RenamePackage(ctx context.Context, id int64, newName string) error {
	return d.client.runExtOp(ctx, OpPackagesRenamePackage, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		return d.client.native.RenamePackage(ctx, b, id, newName)
	})
}

func (d *Delivery) DeletePackage(ctx context.Context, id int64) error {
	return d.client.runExtOp(ctx, OpDeletePackage, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		return d.client.native.DeletePackage(ctx, b, id)
	})
}

func (d *Delivery) DeleteExecutablePackage(ctx context.Context, pkgExecID int64) error {
	return d.client.runExtOp(ctx, OpDeleteExecutablePackage, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		return d.client.native.DeleteExecutablePackage(ctx, b, pkgExecID)
	})
}

func (d *Delivery) TrafficRestrictions(ctx context.Context) ([]map[string]any, error) {
	var out []map[string]jsontext.Value
	err := d.client.runExtOp(ctx, OpGetTrafficRestrictions, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		out, rerr = d.client.native.GetTrafficRestrictions(ctx, b)
		return rerr
	})
	if err != nil {
		return nil, upstreamError("could not list traffic restrictions", err)
	}
	return decodeRawSlice(out)
}

func (d *Delivery) DeleteTrafficRestriction(ctx context.Context, id int64) error {
	return d.client.runExtOp(ctx, OpDeleteTrafficRestriction, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		return d.client.native.DeleteTrafficRestriction(ctx, b, id)
	})
}

func (d *Delivery) UpdateAgentsAutoAssign(ctx context.Context) (bool, error) {
	var out bool
	err := d.client.runExtOp(ctx, OpGetAssignUasAutomatically, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		out, rerr = d.client.native.GetAssignUasAutomatically(ctx, b)
		return rerr
	})
	if err != nil {
		return false, upstreamError("could not get update agent auto-assign setting", err)
	}
	return out, nil
}

func (d *Delivery) SetUpdateAgentsAutoAssign(ctx context.Context, enabled bool) error {
	return d.client.runExtOp(ctx, OpSetAssignUasAutomatically, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		return d.client.native.SetAssignUasAutomatically(ctx, b, enabled)
	})
}

func (d *Delivery) ListUpdateAgents(ctx context.Context) ([]map[string]any, error) {
	var out []map[string]jsontext.Value
	err := d.client.runExtOp(ctx, OpListUpdateAgents, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		out, rerr = d.client.native.GetUpdateAgentsList(ctx, b)
		return rerr
	})
	if err != nil {
		return nil, upstreamError("could not list update agents", err)
	}
	return d.pointReferences(out)
}

func (d *Delivery) UpdatesInfo(ctx context.Context) ([]kscapi.UpdateBundleInfo, error) {
	var out []kscapi.UpdateBundleInfo
	err := d.client.runExtOp(ctx, OpGetUpdatesInfo, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		out, rerr = d.client.native.GetUpdatesInfo(ctx, b, nil)
		return rerr
	})
	if err != nil {
		return nil, upstreamError("could not get updates info", err)
	}
	return out, nil
}

func (d *Delivery) AvailableUpdatesInfo(ctx context.Context, localization string) ([]kscapi.AvailableUpdateComponent, error) {
	var out []kscapi.AvailableUpdateComponent
	err := d.client.runExtOp(ctx, OpGetAvailableUpdatesInfo, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		out, rerr = d.client.native.GetAvailableUpdatesInfo(ctx, b, localization)
		return rerr
	})
	if err != nil {
		return nil, upstreamError("could not get available updates info", err)
	}
	return out, nil
}

func (d *Delivery) VapmBaseReady(ctx context.Context) (bool, error) {
	var out bool
	err := d.client.runExtOp(ctx, OpIsVapmBaseReady, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		out, rerr = d.client.native.IsVapmBaseReady(ctx, b)
		return rerr
	})
	if err != nil {
		return false, upstreamError("could not check VAPM base readiness", err)
	}
	return out, nil
}

func (d *Delivery) VapmAttributesVersion(ctx context.Context) (int64, error) {
	var out int64
	err := d.client.runExtOp(ctx, OpGetVapmAttributesVersion, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		out, rerr = d.client.native.GetVapmAttributesSetVersionNum(ctx, b)
		return rerr
	})
	if err != nil {
		return 0, upstreamError("could not get VAPM attributes version", err)
	}
	return out, nil
}

// --- Licensing ---

func (d *Delivery) IsPackagePublished(ctx context.Context, pkgExecID int64) (bool, error) {
	var out bool
	err := d.client.runExtOp(ctx, OpPackagesIsPackagePublished, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		out, rerr = d.client.native.IsPackagePublished(ctx, b, pkgExecID)
		return rerr
	})
	if err != nil {
		return false, upstreamError("could not complete IsPackagePublished", err)
	}
	return out, nil
}

func (d *Delivery) PublishStandalonePackage(ctx context.Context, publish bool, pkgExecID int64) error {
	return d.client.runExtOp(ctx, OpPackagesPublishStandalonePackage, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		return d.client.native.PublishStandalonePackage(ctx, b, publish, pkgExecID)
	})
}

func (d *Delivery) PublishStandalonePackageForRemoteWebSrv(ctx context.Context, publish bool, pkgExecID int64, webSrvHostID string) error {
	return d.client.runExtOp(ctx, OpPackagesPublishStandalonePackageForRemoteWebSrv, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		return d.client.native.PublishStandalonePackageForRemoteWebSrv(ctx, b, publish, pkgExecID, webSrvHostID)
	})
}

func (d *Delivery) PublishMobileManifest(ctx context.Context, packageID int64) error {
	return d.client.runExtOp(ctx, OpPackagesPublishMobileManifest, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		return d.client.native.PublishMobileManifest(ctx, b, packageID)
	})
}

func (d *Delivery) PrePublishMobilePackage(ctx context.Context, packageID int64) error {
	return d.client.runExtOp(ctx, OpPackagesPrePublishMobilePackage, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		return d.client.native.PrePublishMobilePackage(ctx, b, packageID)
	})
}

func (d *Delivery) PrePublishMobilePackageForRemoteWebSrv(ctx context.Context, packageID int64, webSrvHostID string) error {
	return d.client.runExtOp(ctx, OpPackagesPrePublishMobilePackageForRemoteWebSrv, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		return d.client.native.PrePublishMobilePackageForRemoteWebSrv(ctx, b, packageID, webSrvHostID)
	})
}

func (d *Delivery) PublishMobilePackage(ctx context.Context, packageID int64) error {
	return d.client.runExtOp(ctx, OpPackagesPublishMobilePackage, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		return d.client.native.PublishMobilePackage(ctx, b, packageID)
	})
}

func (d *Delivery) UnpublishMobilePackage(ctx context.Context, packageID int64) error {
	return d.client.runExtOp(ctx, OpPackagesUnpublishMobilePackage, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		return d.client.native.UnpublishMobilePackage(ctx, b, packageID)
	})
}

func (d *Delivery) PublishStandaloneIosPackage(ctx context.Context, publish bool, pkgExecID int64) error {
	return d.client.runExtOp(ctx, OpPackagesPublishStandaloneIosPackage, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		return d.client.native.PublishStandaloneIosPackage(ctx, b, publish, pkgExecID)
	})
}

func (d *Delivery) CancelRecordNewPackage(ctx context.Context, requestID string) error {
	return d.client.runExtOp(ctx, OpPackagesCancelRecordNewPackage, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		return d.client.native.CancelRecordNewPackage(ctx, b, requestID)
	})
}

func (d *Delivery) AllowSharedPrerequisitesInstallation(ctx context.Context, packageID int64, allow bool) error {
	return d.client.runExtOp(ctx, OpPackagesAllowSharedPrerequisitesInstallation, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		return d.client.native.AllowSharedPrerequisitesInstallation(ctx, b, packageID, allow)
	})
}

func (d *Delivery) ResolvePackageLcid(ctx context.Context, packageID int64, lcid int) error {
	return d.client.runExtOp(ctx, OpPackagesResolvePackageLcid, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		return d.client.native.ResolvePackageLcid(ctx, b, packageID, lcid)
	})
}

func (d *Delivery) GetUserAgreements(ctx context.Context) ([]map[string]jsontext.Value, error) {
	var out []map[string]jsontext.Value
	err := d.client.runExtOp(ctx, OpPackagesGetUserAgreements, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		out, rerr = d.client.native.GetUserAgreements(ctx, b)
		return rerr
	})
	if err != nil {
		return nil, upstreamError("could not complete GetUserAgreements", err)
	}
	return out, nil
}

func (d *Delivery) RecordVapmPackageAsync(ctx context.Context, fileID string, options map[string]any) (string, error) {
	var out string
	err := d.client.runExtOp(ctx, OpPackagesRecordVapmPackageAsync, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		out, rerr = d.client.native.RecordVapmPackageAsync(ctx, b, fileID, options)
		return rerr
	})
	if err != nil {
		return "", upstreamError("could not complete RecordVapmPackageAsync", err)
	}
	return out, nil
}

func (d *Delivery) GetIntranetFolderForNewPackage(ctx context.Context, productName, productVersion string) (string, error) {
	var out string
	err := d.client.runExtOp(ctx, OpPackagesGetIntranetFolderForNewPackage, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		out, rerr = d.client.native.GetIntranetFolderForNewPackage(ctx, b, productName, productVersion)
		return rerr
	})
	if err != nil {
		return "", upstreamError("could not complete GetIntranetFolderForNewPackage", err)
	}
	return out, nil
}

func (d *Delivery) GetIntranetFolderForPackage(ctx context.Context, packageID int64) (string, error) {
	var out string
	err := d.client.runExtOp(ctx, OpPackagesGetIntranetFolderForPackage, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		out, rerr = d.client.native.GetIntranetFolderForPackage(ctx, b, packageID)
		return rerr
	})
	if err != nil {
		return "", upstreamError("could not complete GetIntranetFolderForPackage", err)
	}
	return out, nil
}

func (d *Delivery) RecordNewPackage(ctx context.Context, pkgName, fileID, folder, prodName, prodVer, dispName, dispVer string) (int64, error) {
	var out int64
	err := d.client.runExtOp(ctx, OpPackagesRecordNewPackage, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		out, rerr = d.client.native.RecordNewPackage(ctx, b, pkgName, fileID, folder, prodName, prodVer, dispName, dispVer)
		return rerr
	})
	if err != nil {
		return 0, upstreamError("could not complete RecordNewPackage", err)
	}
	return out, nil
}

func (d *Delivery) RecordNewPackage2(ctx context.Context, pkgName, fileID, folder, prodName, prodVer, dispName, dispVer string) (int64, error) {
	var out int64
	err := d.client.runExtOp(ctx, OpPackagesRecordNewPackage2, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		out, rerr = d.client.native.RecordNewPackage2(ctx, b, pkgName, fileID, folder, prodName, prodVer, dispName, dispVer)
		return rerr
	})
	if err != nil {
		return 0, upstreamError("could not complete RecordNewPackage2", err)
	}
	return out, nil
}

func (d *Delivery) RecordNewPackageAsync(ctx context.Context, pkgName, fileID, folder, prodName, prodVer, dispName, dispVer string) (string, error) {
	var out string
	err := d.client.runExtOp(ctx, OpPackagesRecordNewPackageAsync, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		out, rerr = d.client.native.RecordNewPackageAsync(ctx, b, pkgName, fileID, folder, prodName, prodVer, dispName, dispVer)
		return rerr
	})
	if err != nil {
		return "", upstreamError("could not complete RecordNewPackageAsync", err)
	}
	return out, nil
}

func (d *Delivery) RecordNewPackage3(ctx context.Context, fileID string, options map[string]any) (int64, error) {
	var out int64
	err := d.client.runExtOp(ctx, OpPackagesRecordNewPackage3, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		out, rerr = d.client.native.RecordNewPackage3(ctx, b, fileID, options)
		return rerr
	})
	if err != nil {
		return 0, upstreamError("could not complete RecordNewPackage3", err)
	}
	return out, nil
}

func (d *Delivery) RecordNewPackage3Async(ctx context.Context, fileID string, options map[string]any) (string, error) {
	var out string
	err := d.client.runExtOp(ctx, OpPackagesRecordNewPackage3Async, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		out, rerr = d.client.native.RecordNewPackage3Async(ctx, b, fileID, options)
		return rerr
	})
	if err != nil {
		return "", upstreamError("could not complete RecordNewPackage3Async", err)
	}
	return out, nil
}

func (d *Delivery) RemovePackage2(ctx context.Context, packageID int64) (RemovePackage2Result, error) {
	var out RemovePackage2Result
	err := d.client.runExtOp(ctx, OpPackagesRemovePackage2, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		out, rerr = d.client.native.RemovePackage2(ctx, b, packageID)
		return rerr
	})
	if err != nil {
		return RemovePackage2Result{}, upstreamError("could not complete RemovePackage2", err)
	}
	return out, nil
}

func (d *Delivery) GetPackageLoginScript(ctx context.Context, packageID int64) (string, error) {
	var out string
	err := d.client.runExtOp(ctx, OpPackagesGetLoginScript, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		out, rerr = d.client.native.GetPackageLoginScript(ctx, b, packageID)
		return rerr
	})
	if err != nil {
		return "", upstreamError("could not complete GetPackageLoginScript", err)
	}
	return out, nil
}

func (d *Delivery) GetPackageLicenseKey(ctx context.Context, packageID int64) (PackageLicenseKeyResult, error) {
	var out PackageLicenseKeyResult
	err := d.client.runExtOp(ctx, OpPackagesGetLicenseKey, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		out, rerr = d.client.native.GetPackageLicenseKey(ctx, b, packageID)
		return rerr
	})
	if err != nil {
		return PackageLicenseKeyResult{}, upstreamError("could not complete GetPackageLicenseKey", err)
	}
	return out, nil
}

func (d *Delivery) SetPackageLicenseKey(ctx context.Context, packageID int64, keyFileName string, data []byte, removeExisting bool) error {
	return d.client.runExtOp(ctx, OpPackagesSetLicenseKey, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		return d.client.native.SetPackageLicenseKey(ctx, b, packageID, keyFileName, data, removeExisting)
	})
}

func (d *Delivery) ReadPkgCfgFile(ctx context.Context, packageID int64, fileName string) ([]byte, error) {
	var out []byte
	err := d.client.runExtOp(ctx, OpPackagesReadPkgCfgFile, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		out, rerr = d.client.native.ReadPkgCfgFile(ctx, b, packageID, fileName)
		return rerr
	})
	if err != nil {
		return nil, upstreamError("could not complete ReadPkgCfgFile", err)
	}
	return out, nil
}

func (d *Delivery) WritePkgCfgFile(ctx context.Context, packageID int64, fileName string, data []byte) error {
	return d.client.runExtOp(ctx, OpPackagesWritePkgCfgFile, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		return d.client.native.WritePkgCfgFile(ctx, b, packageID, fileName, data)
	})
}

func (d *Delivery) ReadKpdFile(ctx context.Context, packageID int64) ([]byte, error) {
	var out []byte
	err := d.client.runExtOp(ctx, OpPackagesReadKpdFile, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		out, rerr = d.client.native.ReadKpdFile(ctx, b, packageID)
		return rerr
	})
	if err != nil {
		return nil, upstreamError("could not complete ReadKpdFile", err)
	}
	return out, nil
}

func (d *Delivery) GetKpdProfileString(ctx context.Context, packageID int64, profile, key string) (string, error) {
	var out string
	err := d.client.runExtOp(ctx, OpPackagesGetKpdProfileString, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		out, rerr = d.client.native.GetKpdProfileString(ctx, b, packageID, profile, key)
		return rerr
	})
	if err != nil {
		return "", upstreamError("could not complete GetKpdProfileString", err)
	}
	return out, nil
}

func (d *Delivery) WriteKpdProfileString(ctx context.Context, packageID int64, profile, key, value string) error {
	return d.client.runExtOp(ctx, OpPackagesWriteKpdProfileString, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		return d.client.native.WriteKpdProfileString(ctx, b, packageID, profile, key, value)
	})
}

func (d *Delivery) GetPackageRebootOptions(ctx context.Context, packageID int64) (map[string]jsontext.Value, error) {
	var out map[string]jsontext.Value
	err := d.client.runExtOp(ctx, OpPackagesGetRebootOptionsEx, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		out, rerr = d.client.native.GetPackageRebootOptions(ctx, b, packageID)
		return rerr
	})
	if err != nil {
		return nil, upstreamError("could not complete GetPackageRebootOptions", err)
	}
	return out, nil
}

func (d *Delivery) GetIncompatibleAppsInfo(ctx context.Context, packageID int64) ([]map[string]jsontext.Value, error) {
	var out []map[string]jsontext.Value
	err := d.client.runExtOp(ctx, OpPackagesGetIncompatibleAppsInfo, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		out, rerr = d.client.native.GetIncompatibleAppsInfo(ctx, b, packageID)
		return rerr
	})
	if err != nil {
		return nil, upstreamError("could not complete GetIncompatibleAppsInfo", err)
	}
	return out, nil
}

func (d *Delivery) SetRemoveIncompatibleApps(ctx context.Context, packageID int64, remove bool) error {
	return d.client.runExtOp(ctx, OpPackagesSetRemoveIncompatibleApps, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		return d.client.native.SetRemoveIncompatibleApps(ctx, b, packageID, remove)
	})
}

func (d *Delivery) CreateExecutablePkgAsync(ctx context.Context, packageID int64, options map[string]any) (string, error) {
	var out string
	err := d.client.runExtOp(ctx, OpPackagesCreateExecutablePkgAsync, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		out, rerr = d.client.native.CreateExecutablePkgAsync(ctx, b, packageID, options)
		return rerr
	})
	if err != nil {
		return "", upstreamError("could not complete CreateExecutablePkgAsync", err)
	}
	return out, nil
}

func (d *Delivery) CancelCreateExecutablePkg(ctx context.Context, requestID string) error {
	return d.client.runExtOp(ctx, OpPackagesCancelCreateExecutablePkg, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		return d.client.native.CancelCreateExecutablePkg(ctx, b, requestID)
	})
}

func (d *Delivery) UpdateBasesInPackagesAsync(ctx context.Context, packageIDs []int64) (string, error) {
	var out string
	err := d.client.runExtOp(ctx, OpPackagesUpdateBasesInPackagesAsync, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		out, rerr = d.client.native.UpdateBasesInPackagesAsync(ctx, b, packageIDs)
		return rerr
	})
	if err != nil {
		return "", upstreamError("could not complete UpdateBasesInPackagesAsync", err)
	}
	return out, nil
}

func (d *Delivery) CancelUpdateBasesInPackages(ctx context.Context, requestID string) error {
	return d.client.runExtOp(ctx, OpPackagesCancelUpdateBasesInPackages, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		return d.client.native.CancelUpdateBasesInPackages(ctx, b, requestID)
	})
}

func (d *Delivery) RetranslateToVServerAsync(ctx context.Context, packageID int64, vServerID int64) (string, error) {
	var out string
	err := d.client.runExtOp(ctx, OpPackagesRetranslateToVServerAsync, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		out, rerr = d.client.native.RetranslateToVServerAsync(ctx, b, packageID, vServerID)
		return rerr
	})
	if err != nil {
		return "", upstreamError("could not complete RetranslateToVServerAsync", err)
	}
	return out, nil
}

func (d *Delivery) GetPackageMoveRuleInfo(ctx context.Context, ruleID int64) (map[string]jsontext.Value, error) {
	var out map[string]jsontext.Value
	err := d.client.runExtOp(ctx, OpPackagesGetMoveRuleInfo, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		out, rerr = d.client.native.GetPackageMoveRuleInfo(ctx, b, ruleID)
		return rerr
	})
	if err != nil {
		return nil, upstreamError("could not complete GetPackageMoveRuleInfo", err)
	}
	return out, nil
}

func (d *Delivery) GetExecutablePkgFileAsync(ctx context.Context, pkgExecID int64) (string, error) {
	var out string
	err := d.client.runExtOp(ctx, OpPackagesGetExecutablePkgFileAsync, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		out, rerr = d.client.native.GetExecutablePkgFileAsync(ctx, b, pkgExecID)
		return rerr
	})
	if err != nil {
		return "", upstreamError("could not complete GetExecutablePkgFileAsync", err)
	}
	return out, nil
}

func (d *Delivery) CancelGetExecutablePkgFile(ctx context.Context, requestID string) error {
	return d.client.runExtOp(ctx, OpPackagesCancelGetExecutablePkgFile, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		return d.client.native.CancelGetExecutablePkgFile(ctx, b, requestID)
	})
}

func (d *Delivery) GetEulaText(ctx context.Context, eulaID int64) (string, error) {
	var out string
	err := d.client.runExtOp(ctx, OpPackagesGetEulaText, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		out, rerr = d.client.native.GetEulaText(ctx, b, eulaID)
		return rerr
	})
	if err != nil {
		return "", upstreamError("could not complete GetEulaText", err)
	}
	return out, nil
}

func (d *Delivery) AcceptPackageEulas(ctx context.Context, eulaIDs []int64) error {
	return d.client.runExtOp(ctx, OpPackagesAcceptEulas, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		return d.client.native.AcceptPackageEulas(ctx, b, eulaIDs)
	})
}

func (d *Delivery) ResetDefaultServerSpecificSettings(ctx context.Context, packageID int64) error {
	return d.client.runExtOp(ctx, OpPackagesResetDefaultServerSpecificSettings, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		return d.client.native.ResetDefaultServerSpecificSettings(ctx, b, packageID)
	})
}

func (d *Delivery) AddExtendedSign(ctx context.Context, packageID int64, signData []byte) error {
	return d.client.runExtOp(ctx, OpPackagesAddExtendedSign, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		return d.client.native.AddExtendedSign(ctx, b, packageID, signData)
	})
}

func (d *Delivery) AddExtendedSignAsync(ctx context.Context, packageID int64, signData []byte) error {
	return d.client.runExtOp(ctx, OpPackagesAddExtendedSignAsync, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		return d.client.native.AddExtendedSignAsync(ctx, b, packageID, signData)
	})
}

func (d *Delivery) GetPackageInfoFromArchive(ctx context.Context, fileID string) (map[string]jsontext.Value, error) {
	var out map[string]jsontext.Value
	err := d.client.runExtOp(ctx, OpPackagesGetPackageInfoFromArchive, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		out, rerr = d.client.native.GetPackageInfoFromArchive(ctx, b, fileID)
		return rerr
	})
	if err != nil {
		return nil, upstreamError("could not complete GetPackageInfoFromArchive", err)
	}
	return out, nil
}

func (d *Delivery) GetPackagePlugin(ctx context.Context, packageID int64) (map[string]jsontext.Value, error) {
	var out map[string]jsontext.Value
	err := d.client.runExtOp(ctx, OpPackagesGetPackagePlugin, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		out, rerr = d.client.native.GetPackagePlugin(ctx, b, packageID)
		return rerr
	})
	if err != nil {
		return nil, upstreamError("could not complete GetPackagePlugin", err)
	}
	return out, nil
}

func (d *Delivery) UpdateCleanerFileAsync2(ctx context.Context, packageID int64) (string, error) {
	var out string
	err := d.client.runExtOp(ctx, OpPackagesUpdateCleanerFileAsync2, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		out, rerr = d.client.native.UpdateCleanerFileAsync2(ctx, b, packageID)
		return rerr
	})
	if err != nil {
		return "", upstreamError("could not complete UpdateCleanerFileAsync2", err)
	}
	return out, nil
}

func (d *Delivery) CancelUpdateCleanerFileAsync(ctx context.Context, requestID string) error {
	return d.client.runExtOp(ctx, OpPackagesCancelUpdateCleanerFileAsync, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		return d.client.native.CancelUpdateCleanerFileAsync(ctx, b, requestID)
	})
}

func (d *Delivery) GetPackageInfo3(ctx context.Context, packageID int64) (map[string]jsontext.Value, error) {
	var out map[string]jsontext.Value
	err := d.client.runExtOp(ctx, OpPackagesGetPackageInfo3, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		out, rerr = d.client.native.GetPackageInfo3(ctx, b, packageID)
		return rerr
	})
	if err != nil {
		return nil, upstreamError("could not complete GetPackageInfo3", err)
	}
	return out, nil
}

func (d *Delivery) PackageSSRead(ctx context.Context, storageDescr, name, version, section string, timeoutMsec int) (map[string]jsontext.Value, error) {
	var out map[string]jsontext.Value
	err := d.client.runExtOp(ctx, OpPackagesSS_Read, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		out, rerr = d.client.native.PackageSSRead(ctx, b, storageDescr, name, version, section, timeoutMsec)
		return rerr
	})
	if err != nil {
		return nil, upstreamError("could not complete PackageSSRead", err)
	}
	return out, nil
}

func (d *Delivery) PackageSSWrite(ctx context.Context, storageDescr, name, version, section string, data map[string]any, timeoutMsec, opType int) error {
	return d.client.runExtOp(ctx, OpPackagesSS_Write, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		return d.client.native.PackageSSWrite(ctx, b, storageDescr, name, version, section, data, timeoutMsec, opType)
	})
}

func (d *Delivery) PackageSSSectionOperation(ctx context.Context, storageDescr, name, version, section string, timeoutMsec, opType int) error {
	return d.client.runExtOp(ctx, OpPackagesSS_SectionOperation, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		return d.client.native.PackageSSSectionOperation(ctx, b, storageDescr, name, version, section, timeoutMsec, opType)
	})
}

func (d *Delivery) PackageSSGetNames(ctx context.Context, storageDescr, name, version string, timeoutMsec int) ([]string, error) {
	var out []string
	err := d.client.runExtOp(ctx, OpPackagesSS_GetNames, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		out, rerr = d.client.native.PackageSSGetNames(ctx, b, storageDescr, name, version, timeoutMsec)
		return rerr
	})
	if err != nil {
		return nil, upstreamError("could not complete PackageSSGetNames", err)
	}
	return out, nil
}

func (d *Delivery) GetPatchTemplate(ctx context.Context, patchID int64, locID int) (map[string]jsontext.Value, error) {
	var out map[string]jsontext.Value
	err := d.client.runExtOp(ctx, OpPatchParametersGetTemplate, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		out, rerr = d.client.native.GetPatchTemplate(ctx, b, patchID, locID)
		return rerr
	})
	if err != nil {
		return nil, upstreamError("could not complete GetPatchTemplate", err)
	}
	return out, nil
}

func (d *Delivery) SetPatchParameterValues(ctx context.Context, patchID int64, locID int, values map[string]any) error {
	return d.client.runExtOp(ctx, OpPatchParametersSetValues, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		return d.client.native.SetPatchParameterValues(ctx, b, patchID, locID, values)
	})
}

func (d *Delivery) GetPatchParameterValues(ctx context.Context, patchID int64, locID int) (map[string]jsontext.Value, error) {
	var out map[string]jsontext.Value
	err := d.client.runExtOp(ctx, OpPatchParametersGetValues, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		out, rerr = d.client.native.GetPatchParameterValues(ctx, b, patchID, locID)
		return rerr
	})
	if err != nil {
		return nil, upstreamError("could not complete GetPatchParameterValues", err)
	}
	return out, nil
}

func (d *Delivery) SetPatchParameterValuesByPkg(ctx context.Context, packageID int64, values map[string]any) error {
	return d.client.runExtOp(ctx, OpPatchParametersSetValuesByPkg, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		return d.client.native.SetPatchParameterValuesByPkg(ctx, b, packageID, values)
	})
}

func (d *Delivery) GetPatchParameterValuesByPkg(ctx context.Context, packageID int64) (map[string]jsontext.Value, error) {
	var out map[string]jsontext.Value
	err := d.client.runExtOp(ctx, OpPatchParametersGetValuesByPkg, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		out, rerr = d.client.native.GetPatchParameterValuesByPkg(ctx, b, packageID)
		return rerr
	})
	if err != nil {
		return nil, upstreamError("could not complete GetPatchParameterValuesByPkg", err)
	}
	return out, nil
}

func (d *Delivery) ApprovePatch(ctx context.Context, patchID string, options map[string]any) error {
	return d.client.runExtOp(ctx, OpAKPatchesApprovePatch, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		return d.client.native.ApprovePatch(ctx, b, patchID, options)
	})
}

func (d *Delivery) ForbidPatch(ctx context.Context, patchID string, options map[string]any) error {
	return d.client.runExtOp(ctx, OpAKPatchesForbidPatch, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		return d.client.native.ForbidPatch(ctx, b, patchID, options)
	})
}

func (d *Delivery) SetProductAutoUpdateState(ctx context.Context, product map[string]any) error {
	return d.client.runExtOp(ctx, OpIVapmSrvServiceSetProductAutoUpdateState, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		return d.client.native.SetProductAutoUpdateState(ctx, b, product)
	})
}

func (d *Delivery) AddTrafficRestriction(ctx context.Context, restriction map[string]any) (int64, error) {
	var out int64
	err := d.client.runExtOp(ctx, OpTrafficManagerAddRestriction, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		out, rerr = d.client.native.AddTrafficRestriction(ctx, b, restriction)
		return rerr
	})
	if err != nil {
		return 0, upstreamError("could not complete AddTrafficRestriction", err)
	}
	return out, nil
}

func (d *Delivery) UpdateTrafficRestriction(ctx context.Context, restrictionID int64, restriction map[string]any) error {
	return d.client.runExtOp(ctx, OpTrafficManagerUpdateRestriction, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		return d.client.native.UpdateTrafficRestriction(ctx, b, restrictionID, restriction)
	})
}

func (d *Delivery) GetDefaultUpdateAgentRegistrationInfo(ctx context.Context) (map[string]jsontext.Value, error) {
	var out map[string]jsontext.Value
	err := d.client.runExtOp(ctx, OpUaControlGetDefaultUpdateAgentRegistrationInfo, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		out, rerr = d.client.native.GetDefaultUpdateAgentRegistrationInfo(ctx, b)
		return rerr
	})
	if err != nil {
		return nil, upstreamError("could not complete GetDefaultUpdateAgentRegistrationInfo", err)
	}
	return out, nil
}

func (d *Delivery) RegisterUpdateAgent(ctx context.Context, info map[string]any) error {
	return d.client.runExtOp(ctx, OpUaControlRegisterUpdateAgent, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		return d.client.native.RegisterUpdateAgent(ctx, b, info)
	})
}

func (d *Delivery) ModifyUpdateAgent(ctx context.Context, uaHostID string, info map[string]any) error {
	return d.client.runExtOp(ctx, OpUaControlModifyUpdateAgent, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		return d.client.native.ModifyUpdateAgent(ctx, b, uaHostID, info)
	})
}

func (d *Delivery) UnregisterUpdateAgent(ctx context.Context, uaHostID string) error {
	return d.client.runExtOp(ctx, OpUaControlUnregisterUpdateAgent, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		return d.client.native.UnregisterUpdateAgent(ctx, b, uaHostID)
	})
}

func (d *Delivery) GetUpdateAgentInfoNative(ctx context.Context, uaHostID string) (map[string]jsontext.Value, error) {
	var out map[string]jsontext.Value
	err := d.client.runExtOp(ctx, OpUaControlGetUpdateAgentInfo, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		out, rerr = d.client.native.GetUpdateAgentInfoNative(ctx, b, uaHostID)
		return rerr
	})
	if err != nil {
		return nil, upstreamError("could not complete GetUpdateAgentInfoNative", err)
	}
	return out, nil
}

func (d *Delivery) GetUpdateAgentsDisplayInfoForHost(ctx context.Context, hostID string) ([]map[string]jsontext.Value, error) {
	var out []map[string]jsontext.Value
	err := d.client.runExtOp(ctx, OpUaControlGetUpdateAgentsDisplayInfoForHost, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		out, rerr = d.client.native.GetUpdateAgentsDisplayInfoForHost(ctx, b, hostID)
		return rerr
	})
	if err != nil {
		return nil, upstreamError("could not complete GetUpdateAgentsDisplayInfoForHost", err)
	}
	return out, nil
}

func (d *Delivery) RegisterDmzGateway(ctx context.Context, info map[string]any) error {
	return d.client.runExtOp(ctx, OpUaControlRegisterDmzGateway, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		return d.client.native.RegisterDmzGateway(ctx, b, info)
	})
}

func (d *Delivery) RemoveUpdates(ctx context.Context, bundleIDs []string) error {
	return d.client.runExtOp(ctx, OpUpdatesRemoveUpdates, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		return d.client.native.RemoveUpdates(ctx, b, bundleIDs)
	})
}

func (d *Delivery) CancelRemoveUpdates(ctx context.Context, requestID string) error {
	return d.client.runExtOp(ctx, OpUpdatesRemoveUpdatesCancel, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		return d.client.native.CancelRemoveUpdates(ctx, b, requestID)
	})
}

func (d *Delivery) UpdateComponentsAsync(ctx context.Context, params map[string]any, requestID string) error {
	return d.client.runExtOp(ctx, OpUpdCompsUpdateAsync, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		return d.client.native.UpdateComponentsAsync(ctx, b, params, requestID)
	})
}

func (d *Delivery) AsyncUpdateComponents(ctx context.Context, params map[string]any) (string, error) {
	var out string
	err := d.client.runExtOp(ctx, OpUpdCompsAsyncUpdate, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		out, rerr = d.client.native.AsyncUpdateComponents(ctx, b, params)
		return rerr
	})
	if err != nil {
		return "", upstreamError("could not complete AsyncUpdateComponents", err)
	}
	return out, nil
}

func (d *Delivery) StopComponentUpdates(ctx context.Context, requestID string, wait bool) error {
	return d.client.runExtOp(ctx, OpUpdCompsStop, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		return d.client.native.StopComponentUpdates(ctx, b, requestID, wait)
	})
}

func (d *Delivery) DownloadDistributiveAsync(ctx context.Context, distribLocID int, extendedSettings map[string]any) (string, error) {
	var out string
	err := d.client.runExtOp(ctx, OpKLEVerControlDownloadDistributiveAsync, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		out, rerr = d.client.native.DownloadDistributiveAsync(ctx, b, distribLocID, extendedSettings)
		return rerr
	})
	if err != nil {
		return "", upstreamError("could not complete DownloadDistributiveAsync", err)
	}
	return out, nil
}

func (d *Delivery) CancelDownloadDistributive(ctx context.Context, requestID string) error {
	return d.client.runExtOp(ctx, OpKLEVerControlCancelDownloadDistributive, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		return d.client.native.CancelDownloadDistributive(ctx, b, requestID)
	})
}

func (d *Delivery) GetDownloadDistributiveResult(ctx context.Context, requestID string) (string, error) {
	var out string
	err := d.client.runExtOp(ctx, OpKLEVerControlGetDownloadDistributiveResult, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		out, rerr = d.client.native.GetDownloadDistributiveResult(ctx, b, requestID)
		return rerr
	})
	if err != nil {
		return "", upstreamError("could not complete GetDownloadDistributiveResult", err)
	}
	return out, nil
}

func (d *Delivery) ChangeCreatePackage(ctx context.Context, toCreate, notToCreate []int64, params map[string]any) error {
	return d.client.runExtOp(ctx, OpKLEVerControlChangeCreatePackage, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		return d.client.native.ChangeCreatePackage(ctx, b, toCreate, notToCreate, params)
	})
}

func (d *Delivery) GetEulasIDsForPatchPrerequisites(ctx context.Context, patchGlobalID int64, lcid int) ([]int64, error) {
	var out []int64
	err := d.client.runExtOp(ctx, OpVapmControlGetEulasIdsForPatchPrerequisites, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		out, rerr = d.client.native.GetEulasIDsForPatchPrerequisites(ctx, b, patchGlobalID, lcid)
		return rerr
	})
	if err != nil {
		return nil, upstreamError("could not complete GetEulasIDsForPatchPrerequisites", err)
	}
	return out, nil
}

func (d *Delivery) GetSupportedLcidsForPatchPrerequisites(ctx context.Context, patchGlobalID int64, originalLcid int) ([]int, error) {
	var out []int
	err := d.client.runExtOp(ctx, OpVapmControlGetSupportedLcidsForPatchPrerequisites, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		out, rerr = d.client.native.GetSupportedLcidsForPatchPrerequisites(ctx, b, patchGlobalID, originalLcid)
		return rerr
	})
	if err != nil {
		return nil, upstreamError("could not complete GetSupportedLcidsForPatchPrerequisites", err)
	}
	return out, nil
}

func (d *Delivery) DownloadPatchAsync(ctx context.Context, patchGlobalID int64, lcid int, requestID string) error {
	return d.client.runExtOp(ctx, OpVapmControlDownloadPatchAsync, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		return d.client.native.DownloadPatchAsync(ctx, b, patchGlobalID, lcid, requestID)
	})
}

func (d *Delivery) CancelDownloadPatch(ctx context.Context, requestID string) error {
	return d.client.runExtOp(ctx, OpVapmControlCancelDownloadPatch, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		return d.client.native.CancelDownloadPatch(ctx, b, requestID)
	})
}

func (d *Delivery) GetDownloadPatchDataChunk(ctx context.Context, requestID string, startPos, maxSize int) ([]byte, error) {
	var out []byte
	err := d.client.runExtOp(ctx, OpVapmControlGetDownloadPatchDataChunk, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		out, rerr = d.client.native.GetDownloadPatchDataChunk(ctx, b, requestID, startPos, maxSize)
		return rerr
	})
	if err != nil {
		return nil, upstreamError("could not read patch data chunk", err)
	}
	return out, nil
}

func (d *Delivery) GetDownloadPatchResult(ctx context.Context, requestID string) (VapmDownloadPatchResult, error) {
	var out VapmDownloadPatchResult
	err := d.client.runExtOp(ctx, OpVapmControlGetDownloadPatchResult, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		out, rerr = d.client.native.GetDownloadPatchResult(ctx, b, requestID)
		return rerr
	})
	if err != nil {
		return VapmDownloadPatchResult{}, upstreamError("could not complete GetDownloadPatchResult", err)
	}
	return out, nil
}

func (d *Delivery) DeleteFilesForUpdates(ctx context.Context, requestID string) error {
	return d.client.runExtOp(ctx, OpVapmControlDeleteFilesForUpdates, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		return d.client.native.DeleteFilesForUpdates(ctx, b, requestID)
	})
}

func (d *Delivery) DeleteFilesForAllMicrosoftUpdates(ctx context.Context, requestID string) error {
	return d.client.runExtOp(ctx, OpVapmControlDeleteFilesForAllMicrosoftUpdates, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		return d.client.native.DeleteFilesForAllMicrosoftUpdates(ctx, b, requestID)
	})
}

func (d *Delivery) DeleteFilesForAll3rdPartyUpdates(ctx context.Context, requestID string) error {
	return d.client.runExtOp(ctx, OpVapmControlDeleteFilesForAll3rdPartyUpdates, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		return d.client.native.DeleteFilesForAll3rdPartyUpdates(ctx, b, requestID)
	})
}

func (d *Delivery) DeleteFilesForAllUpdates(ctx context.Context, requestID string) error {
	return d.client.runExtOp(ctx, OpVapmControlDeleteFilesForAllUpdates, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		return d.client.native.DeleteFilesForAllUpdates(ctx, b, requestID)
	})
}

func (d *Delivery) CancelDeleteFilesForUpdates(ctx context.Context, requestID string) error {
	return d.client.runExtOp(ctx, OpVapmControlCancelDeleteFilesForUpdates, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		return d.client.native.CancelDeleteFilesForUpdates(ctx, b, requestID)
	})
}

func (d *Delivery) InitiateVapmDownload(ctx context.Context, updateSource int) error {
	return d.client.runExtOp(ctx, OpVapmControlInitiateDownload, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		return d.client.native.InitiateVapmDownload(ctx, b, updateSource)
	})
}

func (d *Delivery) GetUpdateSupportedLanguagesFilter(ctx context.Context, updateSource int) ([]string, error) {
	var out []string
	err := d.client.runExtOp(ctx, OpVapmControlGetUpdateSupportedLanguagesFilter, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		out, rerr = d.client.native.GetUpdateSupportedLanguagesFilter(ctx, b, updateSource)
		return rerr
	})
	if err != nil {
		return nil, upstreamError("could not complete GetUpdateSupportedLanguagesFilter", err)
	}
	return out, nil
}

func (d *Delivery) GetPendingRulesTasks(ctx context.Context) ([]string, error) {
	var out []string
	err := d.client.runExtOp(ctx, OpVapmControlGetPendingRulesTasks, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		out, rerr = d.client.native.GetPendingRulesTasks(ctx, b)
		return rerr
	})
	if err != nil {
		return nil, upstreamError("could not complete GetPendingRulesTasks", err)
	}
	return out, nil
}

func (d *Delivery) ChangePatchApproval(ctx context.Context, updates []any, approvalState int) error {
	return d.client.runExtOp(ctx, OpVapmControlChangeApproval, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		return d.client.native.ChangePatchApproval(ctx, b, updates, approvalState)
	})
}

func (d *Delivery) GetEulasIDsForUpdates(ctx context.Context, updates []any, lcid int) ([]int64, error) {
	var out []int64
	err := d.client.runExtOp(ctx, OpVapmControlGetEulasIdsForUpdates, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		out, rerr = d.client.native.GetEulasIDsForUpdates(ctx, b, updates, lcid)
		return rerr
	})
	if err != nil {
		return nil, upstreamError("could not complete GetEulasIDsForUpdates", err)
	}
	return out, nil
}

func (d *Delivery) GetVapmEulaParams(ctx context.Context, eulaID int64) (*VapmEulaParams, error) {
	var out *VapmEulaParams
	err := d.client.runExtOp(ctx, OpVapmControlGetEulaParams, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		out, rerr = d.client.native.GetVapmEulaParams(ctx, b, eulaID)
		return rerr
	})
	if err != nil {
		return nil, upstreamError("could not complete GetVapmEulaParams", err)
	}
	return out, nil
}

func (d *Delivery) GetVapmEulasInfo(ctx context.Context, eulaIDs []int64) ([]map[string]jsontext.Value, error) {
	var out []map[string]jsontext.Value
	err := d.client.runExtOp(ctx, OpVapmControlGetEulasInfo, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		out, rerr = d.client.native.GetVapmEulasInfo(ctx, b, eulaIDs)
		return rerr
	})
	if err != nil {
		return nil, upstreamError("could not complete GetVapmEulasInfo", err)
	}
	return out, nil
}

func (d *Delivery) AcceptVapmEulas(ctx context.Context, eulaIDs []int64) error {
	return d.client.runExtOp(ctx, OpVapmControlAcceptEulas, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		return d.client.native.AcceptVapmEulas(ctx, b, eulaIDs)
	})
}

func (d *Delivery) DeclineVapmEulas(ctx context.Context, eulaIDs []int64) error {
	return d.client.runExtOp(ctx, OpVapmControlDeclineEulas, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		return d.client.native.DeclineVapmEulas(ctx, b, eulaIDs)
	})
}

func (d *Delivery) ChangeVulnerabilityIgnorance(ctx context.Context, vulnUID, hostID string, ignore bool) error {
	return d.client.runExtOp(ctx, OpVapmControlChangeVulnerabilityIgnorance, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		return d.client.native.ChangeVulnerabilityIgnorance(ctx, b, vulnUID, hostID, ignore)
	})
}

func (d *Delivery) SetPackagesToFixVulnerability(ctx context.Context, vulnUID string, packages []any, params map[string]any) error {
	return d.client.runExtOp(ctx, OpVapmControlSetPackagesToFixVulnerability, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		return d.client.native.SetPackagesToFixVulnerability(ctx, b, vulnUID, packages, params)
	})
}

func (d *Delivery) GetEulasIDsForVulnerabilitiesPatches(ctx context.Context, vulns []any, lcid int) ([]int64, error) {
	var out []int64
	err := d.client.runExtOp(ctx, OpVapmControlGetEulasIdsForVulnerabilitiesPatches, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		out, rerr = d.client.native.GetEulasIDsForVulnerabilitiesPatches(ctx, b, vulns, lcid)
		return rerr
	})
	if err != nil {
		return nil, upstreamError("could not complete GetEulasIDsForVulnerabilitiesPatches", err)
	}
	return out, nil
}

func (d *Delivery) GetEulasIDsForVulnerabilitiesPatches2(ctx context.Context, vulns []any, lcid int, params map[string]any) ([]int64, error) {
	var out []int64
	err := d.client.runExtOp(ctx, OpVapmControlGetEulasIdsForVulnerabilitiesPatches2, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		out, rerr = d.client.native.GetEulasIDsForVulnerabilitiesPatches2(ctx, b, vulns, lcid, params)
		return rerr
	})
	if err != nil {
		return nil, upstreamError("could not complete GetEulasIDsForVulnerabilitiesPatches2", err)
	}
	return out, nil
}

// PointsForDevice checks the current agent before asking KSC for its assigned
// distribution points. An assignment alone cannot establish the delivery route.
func (d *Delivery) PointsForDevice(ctx context.Context, ref DeviceRef) ([]map[string]any, error) {
	if d == nil || d.client == nil {
		return nil, configError("delivery operations require a configured client", nil)
	}
	rows, err := readDeviceData(ctx, d.client, OpUaControlGetUpdateAgentsDisplayInfoForHost, ref, d.client.native.GetUpdateAgentsDisplayInfoForHost)
	if err != nil {
		return nil, err
	}
	return d.pointReferences(rows)
}

func (d *Delivery) pointReferences(rows []map[string]jsontext.Value) ([]map[string]any, error) {
	items, err := decodeRawSlice(rows)
	if err != nil {
		return nil, err
	}
	for _, item := range items {
		delete(item, "record_ref")
		id, ok := item["UaHostId"].(string)
		if !ok || id == "" {
			continue
		}
		ref, err := d.client.EncodeResourceRef(RefKindHostRecord, id)
		if err != nil {
			return nil, upstreamError("invalid point identifier", kscapi.ErrMalformedResponse)
		}
		item["record_ref"] = ref
	}
	return items, nil
}
