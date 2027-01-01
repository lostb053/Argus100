using System.Text.Json;
using System.Text.Json.Serialization;

namespace Argus.Desktop;

// What the agent answers. Fields the window doesn't show are left out.

public sealed record Status(
    AgentInfo Agent,
    List<Machine> Hosts,
    List<Problem> Problems,
    List<Watched>? Eyes,
    List<Pause>? Paused = null,
    string? Update = null,
    List<string>? Worth = null
);

public sealed record AgentInfo(string Version, DateTimeOffset StartedAt);

/// <summary>
/// Fix is what the agent can do about it: start, restart, or busy while it does. Empty if nothing.
/// Dismiss is whether a person can say that it is meant to be like that.
/// </summary>
public sealed record Problem(string Key, string Host, string Level, string Text, string? Fix, bool Dismiss = false);

/// <summary>A machine or a service that is left alone until then. Key is "machine:" and its name, or "service:" and its ID.</summary>
public sealed record Pause(string Key, string Name, DateTimeOffset Until);

/// <summary>No minutes end a pause.</summary>
public sealed record PauseChange(string Key, int Minutes);

public sealed record DismissThis(string Key);

/// <summary>
/// One thing that is watched, for the hundred eyes. Level is unknown when it can't be seen or is switched off,
/// and "none" when looking back to a time when it was not watched.
/// </summary>
public sealed record Watched(string Key, string Kind, string Name, string? Host, string Level, string Note)
{
    /// <summary>Services and checks lie on the left of the tail, machines and their disks in the middle, containers on the right.</summary>
    [JsonIgnore]
    public int Side =>
        Kind switch
        {
            "machine" or "disk" or "drive" => 1,
            "container" or "unit" => 2,
            _ => 0,
        };

    /// <summary>A disk's name alone says nothing.</summary>
    [JsonIgnore]
    public string Title => string.IsNullOrEmpty(Host) || Host == Name ? Name : $"{Name} on {Host}";

    [JsonIgnore]
    public bool Bad => Level is "warn" or "crit" or "down";

    /// <summary>Whether it is trouble, as the agent sees it, and not only worth a look: a disk above 80% isn't yet, one that will soon be full is.</summary>
    [JsonIgnore]
    public bool Trouble =>
        Level is "crit" or "down" || Level == "warn" && (Side == 2 || Kind == "drive" || IsCheck || Note.StartsWith("will ", StringComparison.Ordinal));

    /// <summary>Whether it is a login or a backup that the agent looks after.</summary>
    [JsonIgnore]
    public bool IsCheck => Kind is "login" or "backup";

    /// <summary>Its ID, for a service or a check.</summary>
    [JsonIgnore]
    public string Id => Key[(Key.IndexOf(':') + 1)..];
}

/// <summary>The agent's levels.</summary>
public static class Levels
{
    static readonly string[] Order = ["none", "unknown", "ok", "warn", "crit", "down"];

    public static string Worst(IEnumerable<string> levels) => levels.DefaultIfEmpty("unknown").MaxBy(l => Array.IndexOf(Order, l))!;
}

public sealed record Machine(
    string Name,
    string Source,
    bool Ok,
    string? Error,
    string Level,
    DateTimeOffset CollectedAt,
    DateTimeOffset? LastOkAt,
    long DurationMs,
    HostInfo? Host,
    Cpu? Cpu,
    Memory? Memory,
    List<Route>? Routes,
    List<Disk>? Disks,
    List<Drive>? Drives,
    string? DrivesError,
    List<Unit>? Units,
    string? UnitsError
);

public sealed record HostInfo(string Hostname, string Os, string Platform, string Kernel, long UptimeSec, double[]? Load);

public sealed record Cpu(int Cores, double Percent);

public sealed record Memory(long Total, long Used, double UsedPercent, long SwapTotal, long SwapUsed);

public sealed record Route(string Source, bool Ok, string? Error);

public sealed record Disk(string Mount, string Fs, long Total, long Used, long Free, double UsedPercent, double? FullInDays);

public sealed record Drive(
    string Device,
    string? Model,
    string? Type,
    long Size,
    bool? Passed,
    int TempC,
    long PowerOnHours,
    int? WearPercent,
    long Reallocated,
    long NewlyBad,
    long Pending,
    long Uncorrectable,
    bool Asleep,
    string? Error,
    string? Level = null
);

public sealed record Unit(
    string Kind,
    string Name,
    string State,
    string? Detail,
    bool Up,
    bool Trouble,
    bool Watched,
    string? Image,
    string? Project,
    List<string>? Ports,
    double? CpuPercent,
    long Memory
);

/// <param name="Machines">Those the agent reads, for choosing where a service runs.</param>
public sealed record Catalog(List<ServiceHost> Hosts, List<Service> Services, bool KeysShared, List<KnownMachine>? Machines = null);

/// <param name="Host">The ID of the ServiceHost that it is, or null while no service was put on it.</param>
public sealed record KnownMachine(string Name, List<Address> Addresses, string? Host = null);

public sealed record ServiceHost(string Id, string Name, List<Address> Addresses);

public sealed record Address(
    string Label,
    [property: JsonPropertyName("address")] string Value,
    int Priority,
    [property: JsonIgnore(Condition = JsonIgnoreCondition.WhenWritingNull)] string? Ssid = null
);

public sealed record Service(
    string Id,
    string Name,
    string Type,
    string Host,
    string Scheme,
    int Port,
    string Path,
    bool KeepKey,
    bool HasKey,
    ServiceStatus? Status,
    Uptime? Uptime,
    bool AnyAnswer = false
);

public sealed record ServiceStatus(
    bool Online,
    bool Down,
    DateTimeOffset CheckedAt,
    int HttpCode,
    long LatencyMs,
    string? Via,
    string? Error,
    string? Certificate = null
);

public sealed record Uptime(double? Day, double? Week, double? Month, List<double?> Buckets, List<string>? Levels = null);

public sealed record ServiceType(string Id, string Label, string? KeyHint, int Port, string? Path, bool Fetch);

public sealed record ServiceTypes(List<ServiceType> Types);

/// <summary>What goes wrong without a sound, and the machines whose folders can be looked into.</summary>
public sealed record CheckList(List<Check> Checks, List<CheckMachine> Machines);

/// <summary>A login that has to ask, or a backup that has to come. By is the host that asked when it was set up.</summary>
public sealed record Check(
    string Id,
    string Kind,
    string Name,
    string? Url,
    string? By,
    string? Host,
    string? Path,
    int Hours,
    NewestFile? Newest,
    string Level,
    string Note,
    DateTimeOffset? CheckedAt
);

public sealed record NewestFile(string Name, DateTimeOffset Modified);

public sealed record CheckMachine(string Name, bool Local);

/// <summary>What the agent can start again, and what has to be run once so that it may start more.</summary>
public sealed record FixList(bool On, List<Fix> Fixes, List<Allow> Allow, List<CustomFix> Custom, List<string> Machines);

/// <summary>A fix that somebody wrote. Last is how it went the last time, since the agent was started.</summary>
public sealed record CustomFix(string Id, string Name, string Host, string Script, string Key, bool Busy, Ran? Last);

public sealed record Ran(DateTimeOffset At, bool Well, string Output);

public sealed record CustomChange(string Name, string Host, string Script);

/// <summary>Does is what is run for it. Denied means that the agent may not do that yet. Note says why nothing can be done.</summary>
public sealed record Fix(string Key, string Name, string Host, string? Kind, string? Does, bool Denied, string? Note)
{
    /// <summary>Whether one click is enough.</summary>
    [JsonIgnore]
    public bool Ready => !string.IsNullOrEmpty(Kind) && !Denied;
}

/// <summary>Ask means that the agent can have Windows ask for an administrator, so that nobody has to run the command.</summary>
public sealed record Allow(string Host, string Command, bool Windows, bool Ask);

/// <summary>What Windows is asked about: a service or program by its key, or all services without one.</summary>
public sealed record AllowThis(string Key);

public sealed record Fixed(string Text);

/// <summary>What can be done with one service. State is running, stopped, or empty when that isn't known.</summary>
public sealed record Controlled(
    string Key,
    bool On,
    string? Kind,
    string? Name,
    string Host,
    string? State,
    List<string> Do,
    bool Busy,
    bool Auto,
    bool CanAuto,
    bool GaveUp,
    string? Note,
    List<LogName> Logs,
    Choice Choice,
    string? Does,
    Allow? Allow,
    bool TakeOver,
    List<QuickAction> Actions,
    bool NeedsKey,
    List<OwnFixName>? Fixes = null,
    string? AutoFix = null,
    bool CanWrite = false
);

/// <summary>A fix that was written for one service. Can means that it can be run right now, and Ran is how it went the last time.</summary>
public sealed record OwnFixName(string Id, string Name, bool Can, Ran? Ran);

public sealed record OwnFix(string Id, string Name, string Script);

public sealed record LogName(string Id, string Name);

/// <summary>Something that the service itself can be asked to do.</summary>
public sealed record QuickAction(string Id, string Label);

/// <summary>How a service runs. Without a kind, the agent finds that out.</summary>
public sealed record Choice(
    string Kind,
    bool Auto,
    List<string>? Logs,
    string? Name = null,
    bool Own = false,
    string? Path = null,
    string? Options = null,
    string? Machine = null,
    List<OwnFix>? Fixes = null
);

/// <summary>What there is on a machine that a service may be. What fits comes first.</summary>
public sealed record Candidates(List<string> Kinds, List<Candidate> Programs, List<Candidate> Services, List<Candidate> Containers, List<string> Logs);

public sealed record Candidate(string Name, string? Title, string? Path, bool Own, bool Runs, bool Fits);

public sealed record LogText(string Text);

/// <summary>The Compose files that are known, and the machines to read others from.</summary>
public sealed record Composes(List<CheckMachine> Machines, List<ComposeFile> Files);

public sealed record ComposeFile(string Machine, string Path);

public sealed record Composed(string Machine, string Path, List<ComposeRow> Rows, List<LogName> Services);

/// <summary>One entry of the file, and the ID of the service that it seems to be. Set means that nothing would change.</summary>
public sealed record ComposeRow(string Entry, string Container, string? Image, List<int> Ports, List<string> Logs, string? Service, bool Set);

public sealed record ComposeMatch(string Entry, string Service);

public sealed record History(DateTimeOffset From, DateTimeOffset To, long StepSec, List<HostHistory> Hosts);

public sealed record HostHistory(string Name, List<Point> Points);

public sealed record Point(long At, double Cpu, double Memory);

public sealed record Reliability(DateTimeOffset GeneratedAt, List<RouteReport> Hosts);

public sealed record RouteReport(string Name, string Source, DateTimeOffset Since, List<Window> Windows, List<Outage>? Outages);

public sealed record Window(
    string Name,
    int Polls,
    int Failures,
    double SuccessPercent,
    Dictionary<string, int>? FailuresByKind,
    int OnlyThisRoute,
    int Outages,
    long DowntimeSec,
    int RecoveredDrops,
    long MedianMs,
    long P95Ms,
    string? Level = null
);

public sealed record Outage(DateTimeOffset Start, DateTimeOffset? End, bool Ongoing, long DurationSec, string Kind, string Error);

public sealed record Setup(
    List<SetupMachine> Machines,
    List<string> Listen,
    bool Network,
    bool Writable,
    string Config,
    string Data,
    bool? Autostart,
    List<Network>? Networks = null
);

/// <summary>An address of this computer, and whether the agent listens on it.</summary>
public sealed record Network(string Label, string Address, bool On);

public sealed record NetworkChange(bool On, List<string> Addresses);

public sealed record SetupMachine(string Name, string Mode, string? Address, string? User, string? KeyFile, string? AgentUrl, List<string>? Watch);

public sealed record MachineChange(
    string Name,
    string Mode,
    string? Address,
    string? User,
    string? KeyFile,
    string? AgentUrl,
    List<string>? Watch,
    string? Key,
    string? HostKey,
    string? AgentToken,
    [property: JsonIgnore(Condition = JsonIgnoreCondition.WhenWritingNull)] string? Rename = null
);

public sealed record Probe(string HostKey, string Fingerprint, bool LoggedIn, string? Error);

public sealed record DockerHosts(List<DockerHost> Hosts);

public sealed record DockerHost(string Name, bool On, bool Fixed, string? Error);

public sealed record Alerts(List<AlertChannel> Channels);

public sealed record AlertChannel(string Kind, bool On, string? Server, string? Topic, string? Chat, string? Url, bool HasToken, string? Error);

public sealed record AlertSent(string? Chat);

public sealed record DriveReader(bool Useful, bool On);

public sealed record ReleaseNotes(string Version, DateTimeOffset Published, string Notes, bool Newer);

public sealed record Changelog(string Current, List<ReleaseNotes> Releases);

public sealed record Release(string Current, string Latest, bool Newer, string Page, string? Command);

public sealed record Installed(string Version);

public sealed record Pairing(List<Address> Addresses);

public sealed record PairingCode(string Image, string Link, DateTimeOffset Until);

/// <summary>Everyone with a login, and how they may connect.</summary>
public sealed record AccessList(
    List<Login> Logins,
    SharedLogin Shared,
    List<string> Plain,
    string Fingerprint,
    OwnCertificate Certificate,
    List<Door>? Doors = null
);

/// <summary>A machine that doesn't let a phone in over SSH, and the line for authorized_keys there.</summary>
public sealed record Door(string Machine, string Phone, string Error, string Line);

/// <summary>Twice is another address that uses it at the same time. Keyed are the machines that have its SSH key.</summary>
public sealed record Login(
    string Id,
    string Name,
    string Kind,
    DateTimeOffset Paired,
    bool Manage,
    DateTimeOffset? Seen,
    string? From,
    bool Now,
    string? Twice,
    List<string>? Keyed
);

/// <summary>The token that everything paired up to version 1.6 shares.</summary>
public sealed record SharedLogin(bool On, DateTimeOffset? Seen, string? From, bool Now);

public sealed record OwnCertificate(string? Cert, string? Key, string? Error, DateTimeOffset? Until);

public sealed record CertificateFiles(string Cert, string Key);

public sealed record BrowserCode(string Code, DateTimeOffset Until, List<string> Pages);

public sealed record AgentToken(string Token);

public sealed record NewName(string Name);

public sealed record Found(List<FoundService> Services);

public sealed record FoundService(string Id, string Name, string Type, string Host, string Scheme, int Port, string Path);

public sealed record KeyResults(List<KeyResult>? Results);

public sealed record KeyResult(string Name, bool Found, string Message);

public sealed record Imported(int Hosts, int Services);

public sealed record Failure(string? Error);

// What the window sends.
public sealed record Switch(bool On);

public sealed record Password([property: JsonPropertyName("password")] string Value);

public sealed record Order(
    [property: JsonIgnore(Condition = JsonIgnoreCondition.WhenWritingNull)] List<string>? Hosts,
    [property: JsonIgnore(Condition = JsonIgnoreCondition.WhenWritingNull)] List<string>? Services
);

public sealed record AlertChange(bool On, string Server, string Topic, string Token, string Chat, string Url, bool NoToken);

public sealed record HostChange(string Name, List<Address> Addresses);

public sealed record ServiceChange(
    string Name,
    string Type,
    string Host,
    string Scheme,
    int Port,
    string Path,
    bool KeepKey,
    // Missing keeps the saved key.
    [property: JsonIgnore(Condition = JsonIgnoreCondition.WhenWritingNull)] string? ApiKey,
    bool AnyAnswer
);

public sealed record FixThis(string Key, [property: JsonIgnore(Condition = JsonIgnoreCondition.WhenWritingNull)] string? Do = null);

public sealed record DoAction(string Action);

public sealed record UseCompose(string Machine, string Path, List<ComposeMatch> Matches);

public sealed record CheckChange(string Kind, string Name, string? Url, string? Host, string? Path, int Hours);

public sealed record FetchKeys(string User, string Password, List<string> Services);

public sealed record PairWith(List<string> Addresses);

public sealed record ImportBackup(JsonElement Backup, string Password);

[JsonSourceGenerationOptions(PropertyNamingPolicy = JsonKnownNamingPolicy.CamelCase)]
[JsonSerializable(typeof(Status))]
[JsonSerializable(typeof(Catalog))]
[JsonSerializable(typeof(ServiceTypes))]
[JsonSerializable(typeof(CheckList))]
[JsonSerializable(typeof(CheckChange))]
[JsonSerializable(typeof(FixList))]
[JsonSerializable(typeof(FixThis))]
[JsonSerializable(typeof(CustomChange))]
[JsonSerializable(typeof(AllowThis))]
[JsonSerializable(typeof(Fixed))]
[JsonSerializable(typeof(Controlled))]
[JsonSerializable(typeof(Choice))]
[JsonSerializable(typeof(OwnFix))]
[JsonSerializable(typeof(Candidates))]
[JsonSerializable(typeof(LogText))]
[JsonSerializable(typeof(DoAction))]
[JsonSerializable(typeof(Composes))]
[JsonSerializable(typeof(ComposeFile))]
[JsonSerializable(typeof(Composed))]
[JsonSerializable(typeof(UseCompose))]
[JsonSerializable(typeof(History))]
[JsonSerializable(typeof(Rewind))]
[JsonSerializable(typeof(Reliability))]
[JsonSerializable(typeof(Setup))]
[JsonSerializable(typeof(MachineChange))]
[JsonSerializable(typeof(Probe))]
[JsonSerializable(typeof(DockerHosts))]
[JsonSerializable(typeof(DriveReader))]
[JsonSerializable(typeof(Alerts))]
[JsonSerializable(typeof(AlertChange))]
[JsonSerializable(typeof(AlertSent))]
[JsonSerializable(typeof(Release))]
[JsonSerializable(typeof(Changelog))]
[JsonSerializable(typeof(Installed))]
[JsonSerializable(typeof(Pairing))]
[JsonSerializable(typeof(PairingCode))]
[JsonSerializable(typeof(AccessList))]
[JsonSerializable(typeof(CertificateFiles))]
[JsonSerializable(typeof(BrowserCode))]
[JsonSerializable(typeof(AgentToken))]
[JsonSerializable(typeof(NewName))]
[JsonSerializable(typeof(NetworkChange))]
[JsonSerializable(typeof(Found))]
[JsonSerializable(typeof(KeyResults))]
[JsonSerializable(typeof(Imported))]
[JsonSerializable(typeof(Failure))]
[JsonSerializable(typeof(Switch))]
[JsonSerializable(typeof(Password))]
[JsonSerializable(typeof(Order))]
[JsonSerializable(typeof(HostChange))]
[JsonSerializable(typeof(ServiceChange))]
[JsonSerializable(typeof(FetchKeys))]
[JsonSerializable(typeof(PairWith))]
[JsonSerializable(typeof(ImportBackup))]
[JsonSerializable(typeof(PauseChange))]
[JsonSerializable(typeof(DismissThis))]
[JsonSerializable(typeof(WindowState))]
public sealed partial class Json : JsonSerializerContext;

/// <summary>Where the window was, for the next time.</summary>
public sealed record WindowState(int X, int Y, double Width, double Height, bool Maximized, bool Fits);
