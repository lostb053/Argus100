using System.Net;
using System.Net.Http.Headers;
using System.Net.Http.Json;
using System.Text.Json;
using System.Text.Json.Serialization.Metadata;

namespace Argus.Desktop;

/// <summary>The agent said no; its message is meant for people.</summary>
public sealed class AgentException(string message) : Exception(message);

/// <summary>Talks to the agent on this computer.</summary>
public sealed class AgentClient : IDisposable
{
    readonly HttpClient http = new() { Timeout = TimeSpan.FromMinutes(12) };

    public Uri Page { get; }

    /// <param name="page">The page's address with the token in the fragment, as the agent hands it over.</param>
    public AgentClient(string page)
    {
        Page = new Uri(page);
        http.BaseAddress = new Uri(Page.GetLeftPart(UriPartial.Authority));
        var token = Page.Fragment.StartsWith("#token=", StringComparison.Ordinal) ? Uri.UnescapeDataString(Page.Fragment[7..]) : "";
        http.DefaultRequestHeaders.Authorization = new AuthenticationHeaderValue("Bearer", token);
    }

    public Task<T> Get<T>(string path, JsonTypeInfo<T> type, CancellationToken stop = default) => Read(Send(HttpMethod.Get, path, null, stop), type, stop);

    public Task Do(HttpMethod method, string path) => Done(Send(method, path, null, default));

    public Task Do<T>(HttpMethod method, string path, T body, JsonTypeInfo<T> type) => Done(Send(method, path, JsonContent.Create(body, type), default));

    public Task<TOut> Do<TIn, TOut>(HttpMethod method, string path, TIn body, JsonTypeInfo<TIn> type, JsonTypeInfo<TOut> result) =>
        Read(Send(method, path, JsonContent.Create(body, type), default), result, default);

    public Task<T> Do<T>(HttpMethod method, string path, JsonTypeInfo<T> result) => Read(Send(method, path, null, default), result, default);

    /// <summary>Saves a backup to a file, which only exists once it is complete.</summary>
    public async Task Backup(string password, Stream to)
    {
        using var answer = await Send(HttpMethod.Post, "/v1/backup", JsonContent.Create(new Password(password), Json.Default.Password), default);
        await answer.Content.CopyToAsync(to);
    }

    public Task Restore(Stream file, string password) =>
        Done(
            Send(
                HttpMethod.Post,
                "/v1/restore",
                new MultipartFormDataContent { { new StringContent(password), "password" }, { new StreamContent(file), "file", "backup.zip" } },
                default
            )
        );

    /// <summary>Waits until the agent has started again after <paramref name="before"/>.</summary>
    /// <returns>False if it did not come back in time.</returns>
    public async Task<bool> WaitForRestart(DateTimeOffset before)
    {
        for (var i = 0; i < 90; i++)
        {
            await Task.Delay(500);
            try
            {
                using var quick = new CancellationTokenSource(TimeSpan.FromSeconds(3));
                if ((await Get("/v1/status", Json.Default.Status, quick.Token)).Agent.StartedAt > before)
                    return true;
            }
            catch (Exception e) when (e is HttpRequestException or OperationCanceledException) { } // still starting
        }
        return false;
    }

    async Task<HttpResponseMessage> Send(HttpMethod method, string path, HttpContent? body, CancellationToken stop)
    {
        using var request = new HttpRequestMessage(method, path) { Content = body };
        var answer = await http.SendAsync(request, HttpCompletionOption.ResponseHeadersRead, stop);
        if (answer.IsSuccessStatusCode)
            return answer;
        using (answer)
        {
            if (answer.StatusCode == HttpStatusCode.Unauthorized)
                throw new AgentException("The agent has a new token. Close this window and open it again from the tray icon.");
            string? why = null;
            try
            {
                why = (await answer.Content.ReadFromJsonAsync(Json.Default.Failure, stop))?.Error;
            }
            catch (JsonException) { } // not from the agent
            throw new AgentException(Text.Sentence(why ?? $"The agent answered {(int)answer.StatusCode}"));
        }
    }

    static async Task<T> Read<T>(Task<HttpResponseMessage> sent, JsonTypeInfo<T> type, CancellationToken stop)
    {
        using var answer = await sent;
        return await answer.Content.ReadFromJsonAsync(type, stop) ?? throw new AgentException("The agent sent an empty answer.");
    }

    static async Task Done(Task<HttpResponseMessage> sent) => (await sent).Dispose();

    public void Dispose() => http.Dispose();
}
