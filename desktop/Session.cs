using Avalonia.Threading;

namespace Argus.Desktop;

/// <summary>What is known about the agent, kept fresh while the window is open.</summary>
public sealed class Session(AgentClient client) : IDisposable
{
    static readonly TimeSpan Every = TimeSpan.FromSeconds(5), HistoryEvery = TimeSpan.FromMinutes(1);

    readonly CancellationTokenSource stop = new();
    DateTime historyAt;

    public AgentClient Client { get; } = client;
    public Status? Status { get; private set; }
    public Catalog? Catalog { get; private set; }
    public History? History { get; private set; }
    public List<ServiceType> Types { get; private set; } = [];
    /// <summary>Why the agent can't be asked, or null.</summary>
    public string? Lost { get; private set; }
    public int HistoryHours { get; private set; } = 24;

    /// <summary>Raised on the UI thread after every refresh.</summary>
    public event Action? Changed;

    /// <summary>ok, warn, crit, down, or unknown while there is no answer.</summary>
    public string Level
    {
        get
        {
            if (Lost is not null || Status is null) return "unknown";
            string[] order = ["unknown", "ok", "warn", "crit", "down"];
            return Status.Hosts.Select(h => h.Level).Concat(Status.Problems.Select(p => p.Level)).DefaultIfEmpty("unknown").MaxBy(l => Array.IndexOf(order, l))!;
        }
    }

    public async void Start()
    {
        while (!stop.IsCancellationRequested)
        {
            await Refresh();
            try { await Task.Delay(Every, stop.Token); }
            catch (OperationCanceledException) { return; }
        }
    }

    public async Task Refresh()
    {
        Dispatcher.UIThread.VerifyAccess();
        try
        {
            using var limit = CancellationTokenSource.CreateLinkedTokenSource(stop.Token);
            limit.CancelAfter(TimeSpan.FromSeconds(10));
            var (status, catalog) = (Client.Get("/v1/status", Json.Default.Status, limit.Token), Client.Get("/v1/services", Json.Default.Catalog, limit.Token));
            await Task.WhenAll(status, catalog);
            if (Types.Count == 0) Types = (await Client.Get("/v1/manage", Json.Default.ServiceTypes, limit.Token)).Types;
            if (DateTime.UtcNow - historyAt > HistoryEvery)
            {
                History = await Client.Get($"/v1/history?hours={HistoryHours}", Json.Default.History, limit.Token);
                historyAt = DateTime.UtcNow;
            }
            (Status, Catalog, Lost) = (await status, await catalog, null);
        }
        catch (Exception e) when (e is HttpRequestException or OperationCanceledException or AgentException)
        {
            if (stop.IsCancellationRequested) return;
            Lost = e is AgentException ? e.Message : "The agent is not answering. It may be restarting.";
        }
        Changed?.Invoke();
    }

    public Task ShowHistory(int hours)
    {
        (HistoryHours, historyAt) = (hours, default);
        return Refresh();
    }

    public ServiceType TypeOf(string id) => Types.Find(t => t.Id == id) ?? new ServiceType(id, id, null, 0, null, false);

    public void Dispose()
    {
        stop.Cancel();
        Client.Dispose();
    }
}
