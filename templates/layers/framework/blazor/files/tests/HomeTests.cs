using App.Components;
using Bunit;
using Xunit;

namespace App.Tests;

public sealed class HomeTests : BunitContext
{
    [Fact]
    public void The_page_greets_by_name_and_shows_markup_as_text()
    {
        var page = Render<Home>();
        page.Find("input").Input("<b>Sam</b>");
        Assert.Equal("Hello, <b>Sam</b>!", page.Find("[role=status]").TextContent);
    }
}
