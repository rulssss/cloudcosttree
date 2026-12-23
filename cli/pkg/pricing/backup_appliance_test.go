package pricing

import (
	"context"
	"testing"
)

func backupRow(sku string, attrs map[string]string, unit, usd string) bulkFixtureProduct {
	a := map[string]string{"regionCode": "us-east-1"}
	for k, v := range attrs {
		a[k] = v
	}
	return bulkFixtureProduct{sku: sku, attributes: a, onDemand: []fixtureDimension{{unit: unit, beginRange: "0", endRange: "Inf", usd: usd}}}
}

// us-east-1's real AWSBackup rows (checked 2026-12-23) for the backup
// appliance product (AWS Backup for on-premises and self-managed
// workloads), next to classic VMware through the Backup gateway and the
// appliance rows that aren't plain vault storage (logically air-gapped
// vault, early delete, snapshot fee, node fee).
func TestBackupVaultStorageGBMonthlyPricesApplianceTypes(t *testing.T) {
	vault := func(sku, service, tier, usagetype, usd string) bulkFixtureProduct {
		return backupRow(sku, map[string]string{"vaulttype": "BackupVault", "operation": "Storage", "storagetype": tier, "backup_service": service, "usagetype": usagetype}, "GB-month", usd)
	}
	var rows []bulkFixtureProduct
	for _, svc := range []string{"VMWARE_VM", "MSSQL_DATABASE", "ORACLEDB_DATABASE", "NAS_FILESYSTEM", "SERVER_FILESYSTEM"} {
		rows = append(rows,
			vault(svc+"_W", svc, "Warm", "USE1-WarmStorage-ByteHrs-"+svc, "0.1200000000"),
			vault(svc+"_C", svc, "Cold", "USE1-ColdStorage-ByteHrs-"+svc, "0.0350000000"),
			backupRow(svc+"_LAGV", map[string]string{"vaulttype": "LAGVault", "operation": "Storage", "storagetype": "Warm", "backup_service": svc, "usagetype": "USE1-WarmStorage-ByteHrs-" + svc + "-LAGV"}, "GB-month", "0.1380000000"),
			backupRow(svc+"_ED", map[string]string{"operation": "Storage", "storagetype": "Cold", "backup_service": svc, "usagetype": "USE1-EarlyDelete-ColdByteHrs-" + svc}, "GB-month", "0.0350000000"),
			backupRow(svc+"_SNAP", map[string]string{"operation": "LocalBackup", "backup_service": svc, "usagetype": "USE1-Snapshot-Creation-FixedFee-" + svc}, "Count", "0.1000000000"),
		)
	}
	rows = append(rows,
		vault("VMW_GW_W", "VMware", "Warm", "USE1-WarmStorage-ByteHrs-VirtualMachine", "0.0500000000"),
		vault("VMW_GW_C", "VMware", "Cold", "USE1-ColdStorage-ByteHrs-VirtualMachine", "0.0100000000"),
		backupRow("NODE", map[string]string{"operation": "LocalBackup", "usagetype": "USE1-BackupAppliance-Node-Month"}, "Node-Month", "15.0000000000"),
	)
	bc := newTestBulkClient("AWSBackup", "us-east-1", newBulkFileFixture(rows...))
	ctx := context.Background()

	warm, err := backupVaultWarmStorageGBMonthlyPrices(ctx, bc, "us-east-1")
	if err != nil {
		t.Fatalf("warm: %v", err)
	}
	cold, err := backupVaultColdStorageGBMonthlyPrices(ctx, bc, "us-east-1")
	if err != nil {
		t.Fatalf("cold: %v", err)
	}
	for _, key := range []string{"vmware_vm", "mssql_database", "oracledb_database", "nas_filesystem", "server_filesystem"} {
		if warm[key] != 0.12 {
			t.Errorf("warm[%q] = %v, want 0.12 (not the LAGV 0.138)", key, warm[key])
		}
		if cold[key] != 0.035 {
			t.Errorf("cold[%q] = %v, want 0.035", key, cold[key])
		}
	}
	if warm["vmware"] != 0.05 || cold["vmware"] != 0.01 {
		t.Errorf("gateway vmware = %v/%v, want 0.05/0.01 (kept apart from the appliance's vmware_vm)", warm["vmware"], cold["vmware"])
	}
	if len(warm) != 6 || len(cold) != 6 {
		t.Errorf("warm = %v, cold = %v; want exactly the 5 appliance types plus vmware", warm, cold)
	}
}

// eu-south-2's real appliance fee rows (checked 2026-12-23).
func TestBackupApplianceFees(t *testing.T) {
	row := func(sku string, attrs map[string]string, unit, usd string) bulkFixtureProduct {
		a := map[string]string{"regionCode": "eu-south-2"}
		for k, v := range attrs {
			a[k] = v
		}
		return bulkFixtureProduct{sku: sku, attributes: a, onDemand: []fixtureDimension{{unit: unit, beginRange: "0", endRange: "Inf", usd: usd}}}
	}
	rows := []bulkFixtureProduct{
		row("NODE", map[string]string{"operation": "LocalBackup", "usagetype": "EUS2-BackupAppliance-Node-Month"}, "Node-Month", "16.5000000000"),
		row("LOG_MSSQL", map[string]string{"operation": "LocalBackup", "backup_service": "MSSQL_DATABASE", "usagetype": "EUS2-LogBackup-Creation-Hours-MSSQL_DATABASE"}, "RecoveryPoint-Hours", "0.0110000000"),
		row("LOG_ORA", map[string]string{"operation": "LocalBackup", "backup_service": "ORACLEDB_DATABASE", "usagetype": "EUS2-LogBackup-Creation-Hours-ORACLEDB_DATABASE"}, "RecoveryPoint-Hours", "0.0110000000"),
		// Vault storage is not an appliance fee.
		row("WARM", map[string]string{"operation": "Storage", "vaulttype": "BackupVault", "storagetype": "Warm", "backup_service": "VMWARE_VM", "usagetype": "EUS2-WarmStorage-ByteHrs-VMWARE_VM"}, "GB-month", "0.1320000000"),
	}
	for _, svc := range []string{"VMWARE_VM", "MSSQL_DATABASE", "ORACLEDB_DATABASE", "NAS_FILESYSTEM", "SERVER_FILESYSTEM"} {
		rows = append(rows,
			row("SNAP_"+svc, map[string]string{"operation": "LocalBackup", "backup_service": svc, "usagetype": "EUS2-Snapshot-Creation-FixedFee-" + svc}, "Count", "0.1100000000"),
			row("COPY_"+svc, map[string]string{"operation": "DataTransfer", "backup_service": svc, "usagetype": "EUS2-BackupApplianceCopy-" + svc}, "GB", "0.0220000000"),
		)
	}
	bc := newTestBulkClient("AWSBackup", "eu-south-2", newBulkFileFixture(rows...))

	rates, err := backupApplianceFees(context.Background(), bc, "eu-south-2")
	if err != nil {
		t.Fatalf("backupApplianceFees: %v", err)
	}
	node, snapshot, logBackup, copyFee := rates.NodeMonthly, rates.SnapshotFee, rates.LogBackupRecoveryPointHourly, rates.CopyToAppliancePerGB
	if node != 16.5 {
		t.Errorf("node = %v, want 16.5", node)
	}
	if len(copyFee) != 5 || copyFee["vmware_vm"] != 0.022 || copyFee["nas_filesystem"] != 0.022 {
		t.Errorf("copy = %v, want 0.022 for each of the 5 appliance types", copyFee)
	}
	if len(snapshot) != 5 || snapshot["vmware_vm"] != 0.11 || snapshot["server_filesystem"] != 0.11 {
		t.Errorf("snapshot = %v, want 0.11 for each of the 5 appliance types", snapshot)
	}
	if len(logBackup) != 2 || logBackup["mssql_database"] != 0.011 || logBackup["oracledb_database"] != 0.011 {
		t.Errorf("logBackup = %v, want mssql_database and oracledb_database at 0.011", logBackup)
	}

	if _, err := backupApplianceFees(context.Background(), newTestBulkClient("AWSBackup", "eu-south-2", newBulkFileFixture()), "eu-south-2"); err == nil {
		t.Error("no appliance rows must be an error")
	}
}
