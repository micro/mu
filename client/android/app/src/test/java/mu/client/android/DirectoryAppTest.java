package mu.client.android;

import java.util.List;
import org.json.JSONArray;
import org.json.JSONObject;
import org.junit.Test;
import static org.junit.Assert.*;

public class DirectoryAppTest {
    @Test public void onlyFreePublicAppsWithLocalSlugs() throws Exception {
        JSONArray rows = new JSONArray();
        for (String slug : new String[]{"kanban", "private", "paid", "../mail", "https://other.test", "a?raw=1"}) {
            rows.put(new JSONObject().put("slug", slug).put("name", "Kanban")
                    .put("public", !slug.equals("private")).put("price", slug.equals("paid") ? 10 : 0));
        }
        List<DirectoryApp> result = DirectoryApp.freeApps(rows);
        assertEquals(1, result.size());
        assertEquals("kanban", result.get(0).slug);
    }
}
