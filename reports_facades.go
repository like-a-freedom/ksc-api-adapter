package kscapiadapter

import (
	"context"
	jsontext "encoding/json/jsontext"
	kscapi "github.com/like-a-freedom/ksc-api-adapter/internal/kscapi"
	telemetry "github.com/like-a-freedom/ksc-api-adapter/internal/telemetry"
)

func (r *Reports) GetQuery(ctx context.Context, id int) (kscapi.QueryRecord, error) {
	var out kscapi.QueryRecord
	err := r.client.runExtOp(ctx, OpGetQuery, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		out, rerr = r.client.native.GetQuery(ctx, b, id)
		return rerr
	})
	if err != nil {
		return kscapi.QueryRecord{}, upstreamError("could not get query", err)
	}
	return out, nil
}

func (r *Reports) DeleteQuery(ctx context.Context, id int) error {
	return r.client.runExtOp(ctx, OpDeleteQuery, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		return r.client.native.DeleteQuery(ctx, b, id)
	})
}

func (r *Reports) ListTypes(ctx context.Context) ([]kscapi.ReportTypeSummary, error) {
	var out []kscapi.ReportTypeSummary
	err := r.client.runExtOp(ctx, OpListReportTypes, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		out, rerr = r.client.native.ListReportTypes(ctx, b)
		return rerr
	})
	if err != nil {
		return nil, upstreamError("could not list report types", err)
	}
	return out, nil
}

func (r *Reports) List(ctx context.Context) ([]kscapi.ReportSummary, error) {
	var out []kscapi.ReportSummary
	err := r.client.runExtOp(ctx, OpListReports, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		out, rerr = r.client.native.ListReports(ctx, b)
		return rerr
	})
	if err != nil {
		return nil, upstreamError("could not list reports", err)
	}
	return out, nil
}

func (r *Reports) Get(ctx context.Context, id int) (kscapi.ReportInfo, error) {
	var out kscapi.ReportInfo
	err := r.client.runExtOp(ctx, OpGetReport, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		out, rerr = r.client.native.GetReportInfo(ctx, b, id)
		return rerr
	})
	if err != nil {
		return kscapi.ReportInfo{}, upstreamError("could not get report", err)
	}
	return out, nil
}

func (r *Reports) Delete(ctx context.Context, id int) error {
	return r.client.runExtOp(ctx, OpDeleteReport, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		return r.client.native.DeleteReport(ctx, b, id)
	})
}

func (r *Reports) Dashboards(ctx context.Context) (any, error) {
	var out jsontext.Value
	err := r.client.runExtOp(ctx, OpListDashboards, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		out, rerr = r.client.native.GetAvailableDashboards(ctx, b)
		return rerr
	})
	if err != nil {
		return nil, upstreamError("could not list dashboards", err)
	}
	return decodeRawValue(out)
}

func (r *Reports) ListQueryIDs(ctx context.Context, qType kscapi.QueryType) ([]int, error) {
	var out []int
	err := r.client.runExtOp(ctx, OpListQueryIDs, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		out, rerr = r.client.native.ListQueryIDs(ctx, b, qType)
		return rerr
	})
	if err != nil {
		return nil, upstreamError("could not list query IDs", err)
	}
	return out, nil
}

func (r *Reports) ListQueriesByType(ctx context.Context, qType kscapi.QueryType) ([]kscapi.QueryRecord, error) {
	var out []kscapi.QueryRecord
	err := r.client.runExtOp(ctx, OpListQueriesByType, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		out, rerr = r.client.native.ListQueriesByType(ctx, b, qType)
		return rerr
	})
	if err != nil {
		return nil, upstreamError("could not list queries", err)
	}
	return out, nil
}

func (r *Reports) CreateQuery(ctx context.Context, qType kscapi.QueryType, data map[string]any) (int, error) {
	var out int
	err := r.client.runExtOp(ctx, OpCreateQuery, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		out, rerr = r.client.native.AddQuery(ctx, b, qType, data)
		return rerr
	})
	if err != nil {
		return 0, upstreamError("could not create query", err)
	}
	return out, nil
}

func (r *Reports) UpdateQuery(ctx context.Context, id int, data map[string]any) error {
	return r.client.runExtOp(ctx, OpUpdateQuery, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		return r.client.native.UpdateQuery(ctx, b, id, data)
	})
}

func (r *Reports) ExportQuery(ctx context.Context, id int) ([]byte, error) {
	var out []byte
	err := r.client.runExtOp(ctx, OpExportQuery, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		out, rerr = r.client.native.ExportQuery(ctx, b, id)
		return rerr
	})
	if err != nil {
		return nil, upstreamError("could not export query", err)
	}
	return out, nil
}

func (r *Reports) ImportQuery(ctx context.Context, requiredType kscapi.QueryType, data []byte) (int, error) {
	var out int
	err := r.client.runExtOp(ctx, OpImportQuery, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		out, rerr = r.client.native.ImportQuery(ctx, b, requiredType, data)
		return rerr
	})
	if err != nil {
		return 0, upstreamError("could not import query", err)
	}
	return out, nil
}

func (r *Reports) TypeDetailedInfo(ctx context.Context, reportTypeID int) (kscapi.ReportTypeDetails, error) {
	var out kscapi.ReportTypeDetails
	err := r.client.runExtOp(ctx, OpGetReportTypeInfo, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		out, rerr = r.client.native.GetReportTypeDetailedInfo(ctx, b, reportTypeID)
		return rerr
	})
	if err != nil {
		return kscapi.ReportTypeDetails{}, upstreamError("could not read report type info", err)
	}
	return out, nil
}

func (r *Reports) DefaultInfo(ctx context.Context, reportType int) (kscapi.ReportInfo, error) {
	var out kscapi.ReportInfo
	err := r.client.runExtOp(ctx, OpGetDefaultReportInfo, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		out, rerr = r.client.native.GetDefaultReportInfo(ctx, b, reportType)
		return rerr
	})
	if err != nil {
		return kscapi.ReportInfo{}, upstreamError("could not read default report info", err)
	}
	return out, nil
}

func (r *Reports) Create(ctx context.Context, info map[string]any) (int, error) {
	var out int
	err := r.client.runExtOp(ctx, OpCreateReport, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		out, rerr = r.client.native.AddReport(ctx, b, info)
		return rerr
	})
	if err != nil {
		return 0, upstreamError("could not create report", err)
	}
	return out, nil
}

func (r *Reports) Update(ctx context.Context, reportID int, info map[string]any) error {
	return r.client.runExtOp(ctx, OpUpdateReport, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		return r.client.native.UpdateReport(ctx, b, reportID, info)
	})
}

func (r *Reports) ExecuteAsync(ctx context.Context, reportID int, options map[string]any) (string, error) {
	var out string
	err := r.client.runExtOp(ctx, OpExecuteReportAsync, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		out, rerr = r.client.native.ExecuteReportAsync(ctx, b, reportID, options)
		return rerr
	})
	if err != nil {
		return "", upstreamError("could not execute report", err)
	}
	return out, nil
}

func (r *Reports) AsyncData(ctx context.Context, requestID string, chunkSize int) (kscapi.ReportChunk, error) {
	var out kscapi.ReportChunk
	err := r.client.runExtOp(ctx, OpGetReportAsyncData, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		out, rerr = r.client.native.ExecuteReportAsyncGetData(ctx, b, requestID, chunkSize)
		return rerr
	})
	if err != nil {
		return kscapi.ReportChunk{}, upstreamError("could not read report data", err)
	}
	return out, nil
}

func (r *Reports) CancelAsync(ctx context.Context, requestID string) error {
	return r.client.runExtOp(ctx, OpCancelReportAsync, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		return r.client.native.ExecuteReportAsyncCancel(ctx, b, requestID)
	})
}

func (r *Reports) CreateChartPNG(ctx context.Context, chartData, options map[string]any) ([]byte, error) {
	var out []byte
	err := r.client.runExtOp(ctx, OpCreateReportChartPNG, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		out, rerr = r.client.native.CreateChartPNG(ctx, b, chartData, options)
		return rerr
	})
	if err != nil {
		return nil, upstreamError("could not create chart", err)
	}
	return out, nil
}

func (r *Reports) ListIDs(ctx context.Context) ([]int64, error) {
	var out []int64
	err := r.client.runExtOp(ctx, OpListReportIDs, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		out, rerr = r.client.native.ListReportIDs(ctx, b)
		return rerr
	})
	if err != nil {
		return nil, upstreamError("could not list report IDs", err)
	}
	return out, nil
}

func (r *Reports) CommonData(ctx context.Context, reportID int) (kscapi.ReportSummary, error) {
	var out kscapi.ReportSummary
	err := r.client.runExtOp(ctx, OpGetReportCommonData, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		out, rerr = r.client.native.GetReportCommonData(ctx, b, reportID)
		return rerr
	})
	if err != nil {
		return kscapi.ReportSummary{}, upstreamError("could not read report common data", err)
	}
	return out, nil
}

func (r *Reports) ConstantOutput(ctx context.Context, reportType int, target kscapi.ReportXMLTarget) (map[string]jsontext.Value, error) {
	var out map[string]jsontext.Value
	err := r.client.runExtOp(ctx, OpGetReportConstantOutput, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		out, rerr = r.client.native.GetConstantOutputForReportType(ctx, b, reportType, target)
		return rerr
	})
	if err != nil {
		return nil, upstreamError("could not read constant report output", err)
	}
	return out, nil
}

func (r *Reports) RequestStatisticsData(ctx context.Context, params map[string]any) (string, error) {
	var out string
	err := r.client.runExtOp(ctx, OpRequestReportStats, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		out, rerr = r.client.native.RequestReportStatisticsData(ctx, b, params)
		return rerr
	})
	if err != nil {
		return "", upstreamError("could not request report statistics", err)
	}
	return out, nil
}

func (r *Reports) CancelStatisticsRequest(ctx context.Context, requestID string) error {
	return r.client.runExtOp(ctx, OpCancelReportStats, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		return r.client.native.CancelReportStatisticsRequest(ctx, b, requestID)
	})
}

func (r *Reports) StatisticsData(ctx context.Context, requestID string) (map[string]jsontext.Value, error) {
	var out map[string]jsontext.Value
	err := r.client.runExtOp(ctx, OpGetReportStatsData, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		out, rerr = r.client.native.GetReportStatisticsData(ctx, b, requestID)
		return rerr
	})
	if err != nil {
		return nil, upstreamError("could not read report statistics", err)
	}
	return out, nil
}

func (r *Reports) CollectStatisticsAsync(ctx context.Context, params map[string]any) (string, error) {
	var out string
	err := r.client.runExtOp(ctx, OpCollectReportStatsAsync, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		out, rerr = r.client.native.CollectReportStatisticsAsync(ctx, b, params)
		return rerr
	})
	if err != nil {
		return "", upstreamError("could not collect report statistics", err)
	}
	return out, nil
}

func (r *Reports) CollectStatisticsAsyncGetData(ctx context.Context, requestID string) (map[string]any, error) {
	var out map[string]jsontext.Value
	err := r.client.runExtOp(ctx, OpCollectReportStatsGetData, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		out, rerr = r.client.native.CollectStatisticsAsyncGetData(ctx, b, requestID)
		return rerr
	})
	if err != nil {
		return nil, upstreamError("could not read collected report statistics", err)
	}
	return decodeRawMap(out)
}

func (r *Reports) CancelCollectStatistics(ctx context.Context, requestID string) error {
	return r.client.runExtOp(ctx, OpCancelCollectReportStats, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		return r.client.native.CollectReportStatisticsAsyncCancel(ctx, b, requestID)
	})
}

func (r *Reports) FilterSettings(ctx context.Context, reportID int) (map[string]jsontext.Value, error) {
	var out map[string]jsontext.Value
	err := r.client.runExtOp(ctx, OpGetReportFilterSettings, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		out, rerr = r.client.native.GetReportFilterSettings(ctx, b, reportID)
		return rerr
	})
	if err != nil {
		return nil, upstreamError("could not read report filter settings", err)
	}
	return out, nil
}

func (r *Reports) CancelWaitingForSlaves(ctx context.Context, requestID string) error {
	return r.client.runExtOp(ctx, OpCancelReportWaitSlaves, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		return r.client.native.ExecuteReportAsyncCancelWaitingForSlaves(ctx, b, requestID)
	})
}

func (r *Reports) ResetStatisticsData(ctx context.Context) error {
	return r.client.runExtOp(ctx, OpResetReportStats, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		return r.client.native.ResetReportStatisticsData(ctx, b)
	})
}
