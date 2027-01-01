using Avalonia;
using Avalonia.Controls;

namespace Argus.Desktop.Pages;

/// <summary>One of the places in the rail. It scrolls only when it has to.</summary>
public abstract class Page : UserControl
{
    protected Session Session { get; }

    protected Page(Session session) => Session = session;

    protected void Show(Control body)
    {
        body.Margin = new Thickness(28, 4, 28, 24);
        Content = new ScrollViewer { Content = body, HorizontalScrollBarVisibility = Avalonia.Controls.Primitives.ScrollBarVisibility.Disabled };
    }

    /// <summary>How high the page is when nothing has to scroll.</summary>
    public double FullHeight => Content is ScrollViewer { Content: Control body } ? body.DesiredSize.Height : 0;

    protected static Control Header(string title, params Control?[] actions)
    {
        var h = Ui.Spread(Ui.Label(title, "title"), actions);
        h.MinHeight = 38;
        return h;
    }

    /// <summary>Called every few seconds while it is shown.</summary>
    public abstract void Refresh();

    /// <summary>Called when it is chosen.</summary>
    public virtual void Opened() { }

    /// <summary>Runs f and says what went wrong, if anything.</summary>
    protected async void Try(Func<Task> f)
    {
        try
        {
            await f();
        }
        catch (Exception e) when (Sheet.Expected(e))
        {
            Sheet.Say(this, "That did not work", Sheet.Explain(e));
        }
    }

    /// <summary>Makes a change that restarts the agent, and waits for it.</summary>
    protected async Task Restarting(Func<Task> change)
    {
        var before = (await Session.Client.Get("/v1/status", Json.Default.Status)).Agent.StartedAt;
        await change();
        if (!await Session.Client.WaitForRestart(before))
            throw new AgentException("The agent has not come back yet. Its log says why.");
        await Session.Refresh();
    }
}

/// <summary>Keeps one view per item, so a refresh changes numbers instead of redrawing everything.</summary>
public sealed class Keyed<TItem, TView>(Panel panel, Func<TItem, string> key, Func<TItem, TView> make, Action<TView, TItem> update)
    where TView : Control
{
    readonly Dictionary<string, TView> views = [];

    public IReadOnlyDictionary<string, TView> Views => views;

    public void Show(IReadOnlyList<TItem> items)
    {
        var keys = items.Select(key).ToList();
        foreach (var gone in views.Keys.Except(keys).ToList())
        {
            panel.Children.Remove(views[gone]);
            views.Remove(gone);
        }
        for (var i = 0; i < items.Count; i++)
        {
            if (!views.TryGetValue(keys[i], out var view))
            {
                views[keys[i]] = view = make(items[i]);
                panel.Children.Insert(Math.Min(i, panel.Children.Count), view);
            }
            else if (panel.Children.IndexOf(view) is var at && at != i)
                panel.Children.Move(at, i);
            update(view, items[i]);
        }
    }
}
