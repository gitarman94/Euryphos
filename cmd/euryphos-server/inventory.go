package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
)

// inventoryHistoryFingerprint returns the stable fingerprint used to deduplicate inventory history.
func inventoryHistoryFingerprint(category string, payload []byte) []byte {
	if category != "system" {
		return payload
	}
	var data map[string]any
	decoder := json.NewDecoder(bytes.NewReader(payload))
	decoder.UseNumber()
	if err := decoder.Decode(&data); err != nil {
		return payload
	}
	delete(data, "observed_at")
	delete(data, "uptime_seconds")
	delete(data, "last_boot")
	if memory, ok := data["memory"].(map[string]any); ok {
		delete(memory, "available_bytes")
		delete(memory, "used_bytes")
	}
	if root, ok := data["root_filesystem"].(map[string]any); ok {
		delete(root, "free_bytes")
		delete(root, "available_bytes")
		delete(root, "used_bytes")
	}
	if batteries, ok := data["batteries"].([]any); ok {
		for _, raw := range batteries {
			if battery, ok := raw.(map[string]any); ok {
				delete(battery, "status")
				delete(battery, "capacity_percent")
			}
		}
	}
	canonical, err := json.Marshal(data)
	if err != nil {
		return payload
	}
	return canonical
}

// mapValue returns a map value when the input has the expected type.
func mapValue(value any) map[string]any {
	result, _ := value.(map[string]any)
	if result == nil { return map[string]any{} }
	return result
}

// textValue returns a normalized text value from an inventory field.
func textValue(value any) string {
	if value == nil { return "" }
	return strings.TrimSpace(fmt.Sprint(value))
}

// integerValue converts a supported inventory value to an integer.
func integerValue(value any) any {
	switch number := value.(type) {
	case float64:
		if number < 0 || number > 9.22e18 { return nil }
		return int64(number)
	case int:
		return int64(number)
	case int64:
		return number
	case json.Number:
		result, err := number.Int64()
		if err == nil { return result }
	}
	return nil
}

// floatValue converts a supported inventory value to a floating-point number.
func floatValue(value any) any {
	switch number := value.(type) {
	case float64:
		return number
	case int:
		return float64(number)
	case int64:
		return float64(number)
	case json.Number:
		result, err := strconv.ParseFloat(number.String(), 64)
		if err == nil { return result }
	}
	return nil
}

// applySystemInventory updates the device record from system inventory facts.
func (s *Server) applySystemInventory(ctx context.Context, tx *sql.Tx, deviceID string, payload []byte, observedAt string) error {
	var data map[string]any
	decoder := json.NewDecoder(bytes.NewReader(payload))
	decoder.UseNumber()
	if err := decoder.Decode(&data); err != nil { return err }
	hardware := mapValue(data["hardware"])
	memory := mapValue(data["memory"])
	root := mapValue(data["root_filesystem"])
	var oldSerial, oldUUID, oldManufacturer, oldModel string
	if err := tx.QueryRowContext(ctx, "SELECT serial_number,smbios_uuid,manufacturer,model FROM devices WHERE id=?", deviceID).
		Scan(&oldSerial,&oldUUID,&oldManufacturer,&oldModel); err != nil { return err }
	newSerial := usableIdentity(textValue(hardware["serial_number"]))
	newUUID := normalizeIdentity(usableIdentity(textValue(hardware["smbios_uuid"])))
	if strings.Trim(newUUID,"0")=="" || strings.Trim(newUUID,"f")=="" { newUUID="" }
	newManufacturer := usableIdentity(textValue(hardware["manufacturer"]))
	newModel := usableIdentity(textValue(hardware["model"]))
	oldNormalizedUUID := normalizeIdentity(oldUUID)
	if strings.Trim(oldNormalizedUUID,"0")=="" || strings.Trim(oldNormalizedUUID,"f")=="" { oldNormalizedUUID="" }
	identityChanged :=
		(newSerial!="" && newSerial!=usableIdentity(oldSerial)) ||
		(newUUID!="" && newUUID!=oldNormalizedUUID) ||
		(newManufacturer!="" && newManufacturer!=usableIdentity(oldManufacturer)) ||
		(newModel!="" && newModel!=usableIdentity(oldModel))
	fields := []any{
		textValue(data["hostname"]), textValue(data["fqdn"]),
		textValue(data["os_family"]), textValue(data["os_version"]),
		textValue(data["architecture"]), textValue(data["os_build"]),
		textValue(data["os_install_date"]), textValue(data["os_distribution"]),
		textValue(data["os_distribution_version"]), textValue(data["kernel_version"]),
		textValue(data["directory_type"]), textValue(data["directory_domain"]),
		textValue(data["organizational_unit"]), textValue(data["directory_site"]),
		textValue(hardware["manufacturer"]), textValue(hardware["model"]),
		textValue(hardware["serial_number"]), strings.ToLower(textValue(hardware["smbios_uuid"])),
		textValue(hardware["chassis_type"]), textValue(hardware["cpu_model"]),
		textValue(hardware["cpu_vendor"]), textValue(data["architecture"]),
		integerValue(hardware["physical_cores"]), integerValue(hardware["logical_processors"]),
		integerValue(memory["total_bytes"]), textValue(hardware["bios_version"]),
		textValue(hardware["bios_release_date"]), integerValue(root["total_bytes"]),
		integerValue(root["free_bytes"]), integerValue(root["available_bytes"]),
		textValue(data["last_boot"]), floatValue(data["uptime_seconds"]), textValue(data["timezone"]),
		textValue(data["agent_version"]), observedAt,
	}
	_, err := tx.ExecContext(ctx, `UPDATE devices SET
		hostname=COALESCE(NULLIF(?,''),hostname), fqdn=COALESCE(NULLIF(?,''),fqdn),
		os_family=COALESCE(NULLIF(?,''),os_family), os_version=COALESCE(NULLIF(?,''),os_version),
		os_architecture=COALESCE(NULLIF(?,''),os_architecture), os_build=COALESCE(NULLIF(?,''),os_build),
		os_install_date=COALESCE(NULLIF(?,''),os_install_date),
		os_distribution=COALESCE(NULLIF(?,''),os_distribution),
		os_distribution_version=COALESCE(NULLIF(?,''),os_distribution_version),
		kernel_version=COALESCE(NULLIF(?,''),kernel_version),
		directory_type=COALESCE(NULLIF(?,''),directory_type),
		directory_domain=COALESCE(NULLIF(?,''),directory_domain),
		organizational_unit=COALESCE(NULLIF(?,''),organizational_unit),
		directory_site=COALESCE(NULLIF(?,''),directory_site),
		manufacturer=COALESCE(NULLIF(?,''),manufacturer), model=COALESCE(NULLIF(?,''),model),
		serial_number=COALESCE(NULLIF(?,''),serial_number),
		smbios_uuid=COALESCE(NULLIF(?,''),smbios_uuid),
		chassis_type=COALESCE(NULLIF(?,''),chassis_type),
		cpu_model=COALESCE(NULLIF(?,''),cpu_model), cpu_vendor=COALESCE(NULLIF(?,''),cpu_vendor),
		cpu_architecture=COALESCE(NULLIF(?,''),cpu_architecture),
		cpu_physical_cores=COALESCE(?,cpu_physical_cores),
		cpu_logical_processors=COALESCE(?,cpu_logical_processors),
		memory_total_bytes=COALESCE(?,memory_total_bytes),
		bios_version=COALESCE(NULLIF(?,''),bios_version),
		bios_release_date=COALESCE(NULLIF(?,''),bios_release_date),
		root_total_bytes=COALESCE(?,root_total_bytes), root_free_bytes=COALESCE(?,root_free_bytes),
		root_available_bytes=COALESCE(?,root_available_bytes),
		last_boot=COALESCE(NULLIF(?,''),last_boot), uptime_seconds=COALESCE(?,uptime_seconds),
		timezone=COALESCE(NULLIF(?,''),timezone), agent_version=COALESCE(NULLIF(?,''),agent_version),
		last_inventory_at=? WHERE id=?`, append(fields, deviceID)...)
	if err != nil { return err }
	if identityChanged {
		return s.recordDuplicateCandidates(ctx, tx, deviceID)
	}
	return nil
}

// applyServicesInventory stores the device service inventory.
func (s *Server) applyServicesInventory(ctx context.Context, tx *sql.Tx, deviceID string, payload []byte, observedAt string) error {
	var data map[string]any
	decoder:=json.NewDecoder(bytes.NewReader(payload))
	decoder.UseNumber()
	if err:=decoder.Decode(&data);err!=nil{return err}
	if strings.ToLower(textValue(data["collection_status"]))!="collected"{
		// Unavailable providers must not erase known service inventory.
		return nil
	}
	items,ok:=data["services"].([]any)
	if !ok{return errors.New("services must be an array")}
	if len(items)>20000{return errors.New("service inventory exceeds 20000 records")}
	if _,err:=tx.ExecContext(ctx,"DELETE FROM device_services WHERE device_id=?",deviceID);err!=nil{return err}
	stmt,err:=tx.PrepareContext(ctx,`INSERT INTO device_services(
		device_id,service_key,name,display_name,manager,load_state,active_state,sub_state,start_type,
		account_name,executable_path,process_id,description,status,observed_at
	) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`)
	if err!=nil{return err}
	defer stmt.Close()
	manager:=textValue(data["manager"])
	seen:=make(map[string]bool,len(items))
	for _,raw:=range items{
		item:=mapValue(raw)
		key:=textValue(item["key"])
		if key==""{key=textValue(item["name"])}
		if key==""{return errors.New("service key is required")}
		if seen[key]{return errors.New("duplicate service key")}
		seen[key]=true
		rowManager:=textValue(item["manager"])
		if rowManager==""{rowManager=manager}
		name:=textValue(item["name"])
		if name==""{name=key}
		activeState:=textValue(item["active_state"])
		status:=textValue(item["status"])
		if status==""{status=activeState}
		if _,err:=stmt.ExecContext(ctx,deviceID,key,name,textValue(item["display_name"]),rowManager,
			textValue(item["load_state"]),activeState,textValue(item["sub_state"]),textValue(item["start_type"]),
			textValue(item["account_name"]),textValue(item["executable_path"]),integerValue(item["process_id"]),
			textValue(item["description"]),status,observedAt);err!=nil{return err}
	}
	_,err=tx.ExecContext(ctx,"UPDATE devices SET last_inventory_at=? WHERE id=?",observedAt,deviceID)
	return err
}

// nullableInt converts an optional integer value to a database argument.
func nullableInt(value sql.NullInt64) any {
	if !value.Valid { return nil }
	return value.Int64
}

// nullableBool converts an optional boolean value to a database argument.
func nullableBool(value sql.NullInt64) any {
	if !value.Valid { return nil }
	return value.Int64 != 0
}

// applyStorageInventory stores normalized storage inventory for a device.
func (s *Server) applyStorageInventory(ctx context.Context, tx *sql.Tx, deviceID string, payload []byte, observedAt string) error {
	var data map[string]any
	decoder := json.NewDecoder(bytes.NewReader(payload))
	decoder.UseNumber()
	if err := decoder.Decode(&data); err != nil { return err }
	status := strings.ToLower(textValue(data["collection_status"]))
	if status != "collected" {
		// Unavailable/unsupported collection must not erase the last known inventory.
		return nil
	}
	disks, ok := data["disks"].([]any)
	if !ok { return errors.New("storage disks must be an array") }
	volumes, ok := data["volumes"].([]any)
	if !ok { return errors.New("storage volumes must be an array") }
	if len(disks) > 256 || len(volumes) > 10000 {
		return errors.New("storage inventory exceeds configured record limits")
	}
	if _,err:=tx.ExecContext(ctx,"DELETE FROM device_storage_disks WHERE device_id=?",deviceID);err!=nil{return err}
	if _,err:=tx.ExecContext(ctx,"DELETE FROM device_storage_volumes WHERE device_id=?",deviceID);err!=nil{return err}
	diskStmt,err:=tx.PrepareContext(ctx,`INSERT INTO device_storage_disks(
		device_id,disk_key,name,model,manufacturer,serial_number,interface_type,capacity_bytes,
		logical_block_size,is_removable,is_rotational,status,observed_at
	) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?)`)
	if err!=nil{return err}
	defer diskStmt.Close()
	seenDisks:=make(map[string]bool,len(disks))
	for _,raw:=range disks{
		item:=mapValue(raw)
		key:=textValue(item["key"])
		if key==""{return errors.New("storage disk key is required")}
		if seenDisks[key]{return errors.New("duplicate storage disk key")}
		seenDisks[key]=true
		if _,err:=diskStmt.ExecContext(ctx,deviceID,key,textValue(item["name"]),textValue(item["model"]),
			textValue(item["manufacturer"]),textValue(item["serial_number"]),textValue(item["interface_type"]),
			integerValue(item["capacity_bytes"]),integerValue(item["logical_block_size"]),
			nullableBoolArgument(item["is_removable"]),nullableBoolArgument(item["is_rotational"]),
			textValue(item["status"]),observedAt);err!=nil{return err}
	}
	volumeStmt,err:=tx.PrepareContext(ctx,`INSERT INTO device_storage_volumes(
		device_id,volume_key,name,parent_key,device,filesystem,mount_point,volume_label,
		capacity_bytes,free_bytes,available_bytes,used_bytes,block_size,is_read_only,status,observed_at
	) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`)
	if err!=nil{return err}
	defer volumeStmt.Close()
	seenVolumes:=make(map[string]bool,len(volumes))
	for _,raw:=range volumes{
		item:=mapValue(raw)
		key:=textValue(item["key"])
		if key==""{return errors.New("storage volume key is required")}
		if seenVolumes[key]{return errors.New("duplicate storage volume key")}
		seenVolumes[key]=true
		if _,err:=volumeStmt.ExecContext(ctx,deviceID,key,textValue(item["name"]),textValue(item["parent_key"]),
			textValue(item["device"]),textValue(item["filesystem"]),textValue(item["mount_point"]),
			textValue(item["volume_label"]),integerValue(item["capacity_bytes"]),integerValue(item["free_bytes"]),
			integerValue(item["available_bytes"]),integerValue(item["used_bytes"]),integerValue(item["block_size"]),
			nullableBoolArgument(item["is_read_only"]),textValue(item["status"]),observedAt);err!=nil{return err}
	}
	_,err=tx.ExecContext(ctx,"UPDATE devices SET last_inventory_at=? WHERE id=?",observedAt,deviceID)
	return err
}

// nullableBoolArgument converts an optional boolean field to a database argument.
func nullableBoolArgument(value any) any {
	if value==nil{return nil}
	return boolInt(value)
}

// boolInt converts a boolean value to its SQLite integer representation.
func boolInt(value any) int {
	switch v := value.(type) {
	case bool:
		if v { return 1 }
	case string:
		if strings.EqualFold(strings.TrimSpace(v), "true") || strings.EqualFold(strings.TrimSpace(v), "enabled") { return 1 }
	case float64:
		if v != 0 { return 1 }
	case int:
		if v != 0 { return 1 }
	}
	return 0
}

// applyNetworkInventory stores normalized network interface inventory.
func (s *Server) applyNetworkInventory(ctx context.Context, tx *sql.Tx, deviceID string, payload []byte, observedAt string) error {
	var data map[string]any
	if err := json.Unmarshal(payload, &data); err != nil { return err }
	dnsRaw, _ := json.Marshal(data["dns_servers"])
	dns := string(dnsRaw)
	if data["dns_servers"] == nil { dns = "[]" }
	if _, err := tx.ExecContext(ctx, "DELETE FROM device_network_interfaces WHERE device_id=?", deviceID); err != nil { return err }
	dhcpByName := map[string]map[string]any{}
	dhcpByIndex := map[string]map[string]any{}
	if dhcpRows, ok := data["dhcp_interfaces"].([]any); ok {
		for _, raw := range dhcpRows {
			item := mapValue(raw)
			if name := textValue(item["name"]); name != "" { dhcpByName[name] = item }
			if index := textValue(item["interface_index"]); index != "" { dhcpByIndex[index] = item }
		}
	}
	interfaces, _ := data["interfaces"].([]any)
	localIP, macAddress, connectionType := "", "", ""
	for index, raw := range interfaces {
		item := mapValue(raw)
		name := textValue(item["name"])
		key := textValue(item["index"])
		if key == "" { key = name }
		if key == "" { key = strconv.Itoa(index) }
		dhcp := dhcpByName[name]
		if dhcp == nil { dhcp = dhcpByIndex[key] }
		dhcpEnabled, dhcpServer, dhcpLease, dhcpExpiryEstimated := 0, "", "", 0
		if dhcp != nil {
			dhcpEnabled = boolInt(dhcp["dhcp_enabled"])
			dhcpServer = textValue(dhcp["dhcp_server"])
			dhcpLease = textValue(dhcp["dhcp_lease_expires"])
			dhcpExpiryEstimated = boolInt(dhcp["dhcp_lease_expiry_estimated"])
		}
		addresses := item["addresses"]
		addressJSON, _ := json.Marshal(addresses)
		mtu := integerValue(item["mtu"])
		if _, err := tx.ExecContext(ctx, `INSERT INTO device_network_interfaces(
			device_id,interface_key,name,mac_address,connection_type,state,addresses_json,
			dhcp_enabled,dhcp_server,dhcp_lease_expires,dhcp_lease_expiry_estimated,mtu,observed_at
		) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?)`, deviceID,key,name,textValue(item["mac_address"]),
			textValue(item["connection_type"]),textValue(item["status"]),string(addressJSON),
			dhcpEnabled,dhcpServer,dhcpLease,dhcpExpiryEstimated,mtu,observedAt); err != nil { return err }
		if macAddress == "" && textValue(item["mac_address"]) != "" { macAddress = textValue(item["mac_address"]) }
		if connectionType == "" && textValue(item["status"]) == "up" { connectionType = textValue(item["connection_type"]) }
		if localIP == "" {
			if addrList, ok := addresses.([]any); ok {
				for _, candidate := range addrList {
					value := strings.Split(textValue(candidate), "/")[0]
					ip := net.ParseIP(value)
					if ip != nil && !ip.IsLoopback() && !ip.IsLinkLocalUnicast() {
						localIP = value
						break
					}
				}
			}
		}
	}
	_, err := tx.ExecContext(ctx, `UPDATE devices SET local_ip=COALESCE(NULLIF(?,''),local_ip),
		mac_address=COALESCE(NULLIF(?,''),mac_address),
		default_gateway=COALESCE(NULLIF(?,''),default_gateway),
		dns_servers_json=?, connection_type=COALESCE(NULLIF(?,''),connection_type),
		last_inventory_at=? WHERE id=?`,
		localIP, macAddress, textValue(data["default_gateway"]), dns, connectionType, observedAt, deviceID)
	return err
}

// applySoftwareInventory stores the installed-software inventory.
func (s *Server) applySoftwareInventory(ctx context.Context, tx *sql.Tx, deviceID string, payload []byte, observedAt string) error {
	var items []map[string]any
	if err := json.Unmarshal(payload, &items); err != nil { return err }
	if len(items) > 100000 { return errors.New("software inventory exceeds 100000 records") }
	statement, err := tx.PrepareContext(ctx, `INSERT INTO installed_software(
		device_id,name,name_normalized,version,publisher,package_manager,first_seen_at,last_seen_at
	) VALUES (?,?,?,?,?,?,?,?)
	ON CONFLICT(device_id,name_normalized,version,package_manager) DO UPDATE SET
		publisher=excluded.publisher,last_seen_at=excluded.last_seen_at`)
	if err != nil { return err }
	defer statement.Close()
	for _, item := range items {
		name := textValue(item["name"])
		if name == "" { continue }
		version := textValue(item["version"])
		if _, err := statement.ExecContext(ctx, deviceID, name, strings.ToLower(name), version,
			textValue(item["publisher"]), textValue(item["package_manager"]), observedAt, observedAt); err != nil { return err }
	}
	if _,err:=tx.ExecContext(ctx,"DELETE FROM installed_software WHERE device_id=? AND last_seen_at<?",deviceID,observedAt);err!=nil { return err }
	_, err = tx.ExecContext(ctx, "UPDATE devices SET last_inventory_at=? WHERE id=?", observedAt, deviceID)
	return err
}

// normalizeIdentity normalizes a hardware identity value for comparison.
func normalizeIdentity(value string) string {
	value = strings.ToLower(strings.TrimSpace(value))
	return strings.NewReplacer("-", "", "{", "", "}", "", " ", "").Replace(value)
}

// usableIdentity checks whether a hardware identity value is suitable for matching.
func usableIdentity(value string) string {
	value = strings.ToLower(strings.TrimSpace(value))
	switch value {
	case "", "unknown", "none", "not specified", "default string",
		"to be filled by o.e.m.", "to be filled by oem", "system serial number",
		"serial number", "n/a", "na", "0":
		return ""
	default:
		return value
	}
}

// recordDuplicateCandidates records potential duplicate device identities.
func (s *Server) recordDuplicateCandidates(ctx context.Context, tx *sql.Tx, deviceID string) error {
	var serial, uuidValue, manufacturer, model string
	if err := tx.QueryRowContext(ctx, "SELECT serial_number,smbios_uuid,manufacturer,model FROM devices WHERE id=?", deviceID).
		Scan(&serial,&uuidValue,&manufacturer,&model); err != nil { return err }
	serial = usableIdentity(serial)
	uuidValue = normalizeIdentity(usableIdentity(uuidValue))
	if strings.Trim(uuidValue,"0") == "" || strings.Trim(uuidValue,"f") == "" { uuidValue = "" }
	manufacturer, model = usableIdentity(manufacturer), usableIdentity(model)
	if uuidValue == "" && (serial == "" || manufacturer == "" || model == "") { return nil }
	_, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO device_duplicate_candidates(device_id,candidate_device_id,matched_on,confidence)
		SELECT ?,id,
		CASE WHEN ?<>'' AND lower(replace(replace(replace(replace(smbios_uuid,'-',''),'{',''),'}',''),' ',''))=? THEN 'smbios_uuid'
		ELSE 'serial_manufacturer_model' END,
		'high'
		FROM devices
		WHERE id<>? AND merged_into IS NULL AND status<>'merged'
		AND ((?<>'' AND lower(replace(replace(replace(replace(smbios_uuid,'-',''),'{',''),'}',''),' ',''))=?)
		OR (?<>'' AND ?<>'' AND ?<>'' AND serial_number=? COLLATE NOCASE AND manufacturer=? COLLATE NOCASE AND model=? COLLATE NOCASE))`,
		deviceID,uuidValue,uuidValue,deviceID,uuidValue,uuidValue,serial,manufacturer,model,serial,manufacturer,model)
	return err
}
