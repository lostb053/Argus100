using Avalonia;
using Avalonia.Animation;
using Avalonia.Controls;
using Avalonia.Input;
using Avalonia.Layout;
using Avalonia.Media;
using Avalonia.VisualTree;

namespace Argus.Desktop;

/// <summary>A dialog inside the window, over a dimmed page.</summary>
public sealed class Sheet : Panel
{
    readonly TextBlock error = Ui.Label("", "small", Palette.Red, wrap: true);
    readonly StackPanel body = new() { Spacing = 14 };
    readonly Button? save;
    readonly Func<Task<bool>>? onSave;
    readonly Control? before;
    readonly ScrollViewer scroll;
    readonly Border box;
    bool busy;

    /// <summary>How high the window has to be for it not to scroll.</summary>
    public double FullHeight => box.Bounds.Height + box.Margin.Top + box.Margin.Bottom + Math.Max(0, body.DesiredSize.Height - scroll.Viewport.Height);

    /// <summary>Called however it is closed.</summary>
    public Action? Closed { get; set; }

    Sheet(string title, Control content, string? saveText, Func<Task<bool>>? onSave, Control? extra, double width, Control? before)
    {
        this.onSave = onSave;
        this.before = before;
        var dim = new Border { Background = new SolidColorBrush(Color.FromArgb(170, 4, 7, 10)) };
        dim.PointerPressed += (_, _) =>
        {
            if (onSave is null)
                Close();
        }; // a form is not lost to a stray click
        body.Children.Add(content);
        error.IsVisible = false;
        if (saveText is not null)
        {
            save = Ui.Button(saveText, () => _ = Save(), "primary");
            save.IsDefault = true;
        }
        var actions = new Grid { ColumnDefinitions = new ColumnDefinitions("*,Auto") };
        if (extra is not null)
        {
            extra.HorizontalAlignment = HorizontalAlignment.Left;
            actions.Children.Add(extra);
        }
        var end = Ui.Row(8, Ui.Button(onSave is null ? "Close" : "Cancel", Close), save);
        Grid.SetColumn(end, 1);
        actions.Children.Add(end);

        scroll = new ScrollViewer { Content = body };
        box = Ui.Card(
            new Grid
            {
                RowDefinitions = new RowDefinitions("Auto,*,Auto,Auto"),
                RowSpacing = 16,
                Children = { Ui.Label(title, "heading"), At(scroll, 1), At(error, 2), At(actions, 3) },
            }
        );
        ((TextBlock)((Grid)box.Child!).Children[0]).FontSize = 18;
        box.Width = width;
        box.Padding = new Thickness(22);
        box.CornerRadius = new CornerRadius(16);
        box.BorderBrush = Palette.HairlineStrong;
        box.BoxShadow = BoxShadows.Parse("0 24 64 0 #80000000");
        box.Margin = new Thickness(24, 48);
        box.HorizontalAlignment = HorizontalAlignment.Center;
        box.VerticalAlignment = VerticalAlignment.Center;
        KeyboardNavigation.SetTabNavigation(box, KeyboardNavigationMode.Cycle);
        Children.Add(dim);
        Children.Add(box);
        if (Motion.Allowed)
        {
            Opacity = 0;
            Transitions = [new DoubleTransition { Property = OpacityProperty, Duration = TimeSpan.FromMilliseconds(130) }];
        }
        KeyDown += (_, e) =>
        {
            if (e.Key != Key.Escape)
                return;
            e.Handled = true;
            Close();
        };
    }

    static Control At(Control c, int row)
    {
        Grid.SetRow(c, row);
        return c;
    }

    static Panel? Layer(Visual from) => (TopLevel.GetTopLevel(from) as MainWindow)?.Sheets;

    /// <param name="onSave">Returns false to keep it open. An error it throws is shown in the sheet.</param>
    /// <param name="extra">Shown at the other end, such as a delete button.</param>
    public static Sheet Open(
        Visual from,
        string title,
        Control content,
        string? save = null,
        Func<Task<bool>>? onSave = null,
        Control? extra = null,
        double width = 460
    )
    {
        var layer = Layer(from) ?? throw new InvalidOperationException("no window");
        var sheet = new Sheet(title, content, save, onSave, extra, width, TopLevel.GetTopLevel(from)?.FocusManager?.GetFocusedElement() as Control);
        layer.Children.Add(sheet);
        layer.IsVisible = true;
        sheet.Opacity = 1;
        // Once it is laid out: before that, its fields are not there yet.
        Avalonia.Threading.Dispatcher.UIThread.Post(
            () =>
            {
                var first = sheet.GetVisualDescendants().OfType<TextBox>().FirstOrDefault(t => t.IsEffectivelyVisible && t.IsEffectivelyEnabled) as Control;
                (first ?? sheet.save ?? sheet.GetVisualDescendants().OfType<Button>().FirstOrDefault())?.Focus();
            },
            Avalonia.Threading.DispatcherPriority.Loaded
        );
        return sheet;
    }

    public static Sheet Say(Visual from, string title, string text) => Open(from, title, Ui.Label(text, "muted", wrap: true));

    /// <summary>Asks before something that can't be undone.</summary>
    public static void Ask(Visual from, string title, string text, string yes, Func<Task> action) =>
        Open(from, title, Ui.Label(text, "muted", wrap: true), yes, async () =>
        {
            await action();
            return true;
        });

    public void Replace(Control content)
    {
        body.Children.Clear();
        body.Children.Add(content);
    }

    public void Close()
    {
        if (busy || Parent is not Panel layer)
            return;
        layer.Children.Remove(this);
        layer.IsVisible = layer.Children.Count > 0;
        before?.Focus();
        Closed?.Invoke();
    }

    async Task Save()
    {
        if (busy || onSave is null)
            return;
        error.IsVisible = false;
        busy = true;
        save!.IsEnabled = body.IsEnabled = false;
        var done = false;
        try
        {
            done = await onSave();
        }
        catch (Exception e) when (Expected(e))
        {
            error.Text = Explain(e);
            error.IsVisible = true;
        }
        finally
        {
            busy = false;
            save.IsEnabled = body.IsEnabled = true;
        }
        if (done)
            Close();
    }

    public static bool Expected(Exception e) =>
        e is AgentException or HttpRequestException or IOException or UnauthorizedAccessException or OperationCanceledException;

    public static string Explain(Exception e) => e is HttpRequestException or OperationCanceledException ? "The agent is not answering." : e.Message;
}
