import type { components } from './schema';

// Aliases for the schemas the app uses most. Add more here as screens need
// them; never hand-write a type that exists in the schema.
export type Schemas = components['schemas'];

export type ErrorBody = Schemas['Error'];
export type Role = Schemas['Role'];
export type Severity = Schemas['Severity'];
export type User = Schemas['User'];
export type Me = Schemas['Me'];
export type Overview = Schemas['Overview'];
export type OverviewSummary = Schemas['OverviewSummary'];
export type DeviceSummary = Schemas['DeviceSummary'];
export type Device = Schemas['Device'];
export type DeviceDetail = Schemas['DeviceDetail'];
export type About = Schemas['About'];
export type StreamDeviceStatus = Schemas['StreamDeviceStatus'];
export type StreamDeviceSummary = Schemas['StreamDeviceSummary'];
export type StreamMetrics = Schemas['StreamMetrics'];
export type StreamProbe = Schemas['StreamProbe'];
export type StreamSnapshot = Schemas['StreamSnapshot'];
export type Alert = Schemas['Alert'];

// Data screens (phase 4 plan 3). DeviceStatus is the hub's online/offline/never;
// the StatusDot status in @/ui is a different, display-only type.
export type DeviceStatus = Schemas['DeviceStatus'];
export type LatestValue = Schemas['LatestValue'];
export type MetricPoint = Schemas['MetricPoint'];
export type MetricSeries = Schemas['MetricSeries'];
export type MetricsResponse = Schemas['MetricsResponse'];
export type Inventory = Schemas['Inventory'];
export type ProbeKind = Schemas['ProbeKind'];
export type Probe = Schemas['Probe'];
export type ProbeList = Schemas['ProbeList'];
export type ProbeHistory = Schemas['ProbeHistory'];
export type ProbeHistoryPoint = Schemas['ProbeHistoryPoint'];
export type AlertFacts = Schemas['AlertFacts'];
export type AlertList = Schemas['AlertList'];
export type AttentionItem = Schemas['AttentionItem'];
export type AttentionList = Schemas['AttentionList'];
export type SnapshotResponse = Schemas['SnapshotResponse'];
export type SnapshotKind = SnapshotResponse['kind'];
export type ContainersSnapshot = Schemas['ContainersSnapshot'];
export type ContainerInfo = Schemas['ContainerInfo'];
export type SmartSnapshot = Schemas['SmartSnapshot'];
export type SmartDisk = Schemas['SmartDisk'];
export type PoolsSnapshot = Schemas['PoolsSnapshot'];
export type PoolInfo = Schemas['PoolInfo'];
export type ServicesSnapshot = Schemas['ServicesSnapshot'];
export type StatusPage = Schemas['StatusPage'];
export type StatusPageList = Schemas['StatusPageList'];

// Mobile schemas from phase 4 plan 1. The "Body" suffix keeps them apart from the
// app-side types of the same idea in src/api/mobileAuth.ts.
export type MobilePairCompleteBody = Schemas['MobilePairCompleteRequest'];
export type MobileLoginBody = Schemas['MobileLoginRequest'];
export type MobileSessionBody = Schemas['MobileSession'];
export type MobileUser = Schemas['MobileUser'];
export type MobileHubInfo = Schemas['MobileHubInfo'];
export type MobilePushRequest = Schemas['MobilePushRequest'];
export type MobilePushStatus = Schemas['MobilePushStatus'];
export type MobileSummary = Schemas['MobileSummary'];
export type MobileDevice = Schemas['MobileDevice'];
export type MobileDeviceList = Schemas['MobileDeviceList'];
